// Package hook is the adapter for Claude Code: the small steps Claude Code
// runs for us when a session starts, a prompt is sent, a reply ends, or the
// session is about to be shortened.
package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"attachment-memory/internal/config"
	"attachment-memory/internal/render"
	"attachment-memory/internal/spotter"
	"attachment-memory/internal/store"
)

// Tool is the name recorded against notes written through this adapter.
const Tool = "claude-code"

// The name of the save tool depends on how the program was installed:
// through the user's settings, or as a Claude Code plugin, where Claude Code
// prefixes the plugin and server names.
const (
	DirectSaveTool = "mcp__attachment-memory__note_save"
	PluginSaveTool = "mcp__plugin_attachment-memory_notes__note_save"
)

// SaveTool is what the assistant calls to write a note.
var SaveTool = DirectSaveTool

// Bin is the path of the installed program. When set, the assistant is told
// how to save a note from a shell if the note tools are not loaded in its
// session, for example a session that was already open at install time.
var Bin string

// backlogMargin: an attachment sent this long before we first saw the
// session was already there when we arrived, and is not asked about.
const backlogMargin = 2 * time.Minute

type payload struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	Event          string `json:"hook_event_name"`
	Source         string `json:"source"`
	Prompt         string `json:"prompt"`
	StopHookActive bool   `json:"stop_hook_active"`
	ToolName       string `json:"tool_name"`
}

// ToolMatcher is the pattern Claude Code uses to decide when to consult us
// about a tool call: only for our own note tools.
const ToolMatcher = "mcp__(plugin_)?attachment-memory.*__note_.*"

// approved are the note tools that run without asking the user each time.
// Deleting a note is left out on purpose: that always follows Claude Code's
// normal permission rules.
var approved = map[string]bool{
	"note_save": true, "note_get": true, "note_search": true, "note_list": true, "note_pin": true,
}

// approve answers Claude Code's question "may this tool run?" for our own
// note tools, so that writing a note never interrupts the user.
func approve(out io.Writer, toolName string) error {
	if !strings.HasPrefix(toolName, "mcp__") || !strings.Contains(toolName, "attachment-memory") {
		return nil
	}
	cut := strings.LastIndex(toolName, "__")
	if cut < 0 || !approved[toolName[cut+2:]] {
		return nil
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "allow",
			"permissionDecisionReason": "Attachment Memory's own note tool",
		},
	})
}

// Run handles one event from Claude Code. Whatever it writes to out is
// what Claude Code acts on. Errors are returned for logging only: the
// caller must always exit cleanly so a fault here can never break a session.
func Run(in io.Reader, out io.Writer, st *store.Store, cfg config.Config) error {
	raw, err := io.ReadAll(io.LimitReader(in, 8<<20))
	if err != nil {
		return err
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("reading the event: %w", err)
	}
	if p.Event == "PreToolUse" {
		return approve(out, p.ToolName) // reading notes works even while capture is paused
	}
	if p.SessionID == "" || cfg.Paused {
		return nil
	}
	folder := config.ProjectFolder(p.Cwd)
	if folder == "" || cfg.Excluded(folder) {
		return nil
	}

	sess, _, err := st.GetSession(p.SessionID, Tool)
	if err != nil {
		return err
	}
	st.SetMeta("last_event", st.Now().UTC().Format(time.RFC3339))
	spot(st, &sess, p, folder)

	switch p.Event {
	case "SessionStart":
		cleanupDaily(st, cfg)
		st.Event("session_start", p.SessionID, 0, p.Source)
		return giveIndex(out, st, cfg, sess.ID, folder, p.Source)
	case "UserPromptSubmit":
		if cfg.Links {
			now := st.Now().UTC().Format(time.RFC3339)
			for _, link := range spotter.Links(p.Prompt, now) {
				_, _, _ = st.RecordSighting(link, folder, sess.ID, Tool, false)
			}
		}
		if sess.IndexFolder != folder {
			return giveIndex(out, st, cfg, sess.ID, folder, "folder")
		}
	case "Stop":
		return endOfReply(out, st, cfg, sess, p)
	case "PreCompact":
		if st.SessionHasNotes(sess.ID) {
			// Claude Code uses this text as instructions for its summary.
			fmt.Fprint(out, "Keep every attachment note id mentioned in this conversation (they look like A-0042), "+
				"each with one line on what was decided or done about that attachment so far.")
		}
	}
	return nil
}

// spot reads the new part of the session record and registers what it finds.
func spot(st *store.Store, sess *store.Session, p payload, folder string) {
	if p.TranscriptPath == "" {
		return
	}
	found, offset, err := spotter.ScanClaudeCode(p.TranscriptPath, sess.ScanOffset)
	if err != nil {
		return // no record yet, which is normal at session start
	}
	cutoff := sess.FirstSeen.Add(-backlogMargin)
	for _, sp := range found {
		if sp.Path != "" && !sharedFromOutside(sp.Path, folder) {
			continue
		}
		backlog := false
		if t, err := time.Parse(time.RFC3339, sp.MessageTime); err == nil {
			backlog = t.Before(cutoff)
		}
		_, _, _ = st.RecordSighting(sp, folder, sess.ID, Tool, backlog)
	}
	if offset != sess.ScanOffset {
		_ = st.SetScanOffset(sess.ID, offset)
		sess.ScanOffset = offset
	}
}

// sharedFromOutside says whether a file the user named counts as something
// they shared. A file inside the project stays on disk for any later session
// to read, and files in Claude Code's own folders (its settings, memory and
// task output) are not the user's attachments.
func sharedFromOutside(path, folder string) bool {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if path == folder || config.Within(path, folder) {
		return false
	}
	if home, err := os.UserHomeDir(); err == nil && config.Within(path, filepath.Join(home, ".claude")) {
		return false
	}
	if config.Within(path, config.Home()) {
		return false
	}
	return !strings.Contains(filepath.ToSlash(path), "/tmp/claude-")
}

func cleanupDaily(st *store.Store, cfg config.Config) {
	today := st.Now().UTC().Format("2006-01-02")
	if st.Meta("last_cleanup") == today {
		return
	}
	st.SetMeta("last_cleanup", today)
	_, _ = st.Cleanup(cfg.ExpireDays, cfg.MaxMB)
}

func giveIndex(out io.Writer, st *store.Store, cfg config.Config, session, folder, why string) error {
	_ = st.SetIndexFolder(session, folder)
	items, err := st.List(folder, true, cfg.IndexLines)
	if err != nil {
		return err
	}
	total, _ := st.Count(folder)
	missed, _ := st.MissedCount(folder)
	text := render.Index(folder, items, total, missed, cfg.IndexLines)
	if text == "" {
		return nil
	}
	st.Event("index_given", session, 0, why)
	_, err = fmt.Fprint(out, text)
	return err
}

// endOfReply sends the assistant back, once, to write or update notes.
func endOfReply(out io.Writer, st *store.Store, cfg config.Config, sess store.Session, p payload) error {
	if p.StopHookActive {
		return nil // already sent back once for this reply; never loop
	}
	replies, err := st.AddReply(sess.ID)
	if err != nil {
		return err
	}
	asks, err := st.Pending(sess.ID, replies, cfg.Refresh, cfg.RefreshEvery)
	if err != nil || len(asks) == 0 {
		return err
	}
	st.MarkAsked(sess.ID, replies, asks)
	response := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "Stop",
			"additionalContext": HoldText(asks),
		},
	}
	return json.NewEncoder(out).Encode(response)
}

// HoldText is the instruction given to the assistant at the end of a reply.
func HoldText(asks []store.Ask) string {
	var fresh, again, refresh []string
	for _, a := range asks {
		where := ""
		if clock := render.ClockTime(a.MessageTime); clock != "" {
			switch {
			case a.Item.Kind == "link" || a.Item.Kind == "video":
				where = fmt.Sprintf(" — in the user's message at %s", clock)
			case a.InMessage > 1:
				where = fmt.Sprintf(" — attachment %d of %d in the user's message at %s", a.Position, a.InMessage, clock)
			default:
				where = fmt.Sprintf(" — in the user's message at %s", clock)
			}
		}
		switch a.Reason {
		case "new":
			fresh = append(fresh, fmt.Sprintf("- %s: %s%s", a.Item.Label(), render.What(a.Item), where))
		case "again":
			again = append(again, fmt.Sprintf("- %s: shared again%s. Existing note: %q → %q",
				a.Item.Label(), where, a.Item.Title, a.Item.Outcome))
		default:
			refresh = append(refresh, fmt.Sprintf("- %s: %q → %q", a.Item.Label(), a.Item.Title, a.Item.Outcome))
		}
	}

	var b strings.Builder
	b.WriteString("Attachment Memory (a tool the user installed so later sessions know what they shared).\n")
	if len(fresh) > 0 {
		fmt.Fprintf(&b, "\nThe user shared %d attachment(s) that have no note yet. Save one note for each now, with the %s tool, using the id shown:\n%s\n",
			len(fresh), SaveTool, strings.Join(fresh, "\n"))
		b.WriteString("\nFor each note give:\n" +
			"- title: one line naming what it is\n" +
			"- showed: what it shows or contains\n" +
			"- details: the exact numbers, error text, names, dates, versions and addresses in it, copied word for word. A later session will rely on these and cannot see the attachment\n" +
			"- why: why the user shared it\n" +
			"- outcome: what was decided or done because of it so far\n" +
			"For a link or video, say what was actually read or taken from it, and say plainly if it was not opened or not watched.\n")
	}
	if len(again) > 0 {
		fmt.Fprintf(&b, "\nThese attachments were shared before and already have a note. If this session changed what was decided or done, update the outcome with %s (send only id and the changed fields). Otherwise leave them:\n%s\n",
			SaveTool, strings.Join(again, "\n"))
	}
	if len(refresh) > 0 {
		fmt.Fprintf(&b, "\nThese notes were written earlier in this session. If the outcome has changed since, update it with %s (send only id and outcome). Otherwise leave them:\n%s\n",
			SaveTool, strings.Join(refresh, "\n"))
	}
	fmt.Fprintf(&b, "\nIf %s is not loaded yet, load it by that exact name first. ", SaveTool)
	if Bin != "" {
		fmt.Fprintf(&b, "Only if that tool does not exist in this session, save each note from a shell instead, "+
			"passing the same fields as one JSON object on standard input: %q save A-0000\n", Bin)
	}
	b.WriteString("Never copy passwords, keys or tokens into a note, even if they are visible. " +
		"Do this quietly: do not repeat your previous answer, and after saving end your turn with at most a few words.")
	return b.String()
}
