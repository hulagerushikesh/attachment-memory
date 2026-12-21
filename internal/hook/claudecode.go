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
	"attachment-memory/internal/secrets"
	"attachment-memory/internal/spotter"
	"attachment-memory/internal/store"
)

// Tool is the name recorded against notes written through this adapter.
var Tool = "claude-code"

// Codex switches the adapter to Codex: its session record, and the shapes
// Codex expects back from these steps. Codex runs the same plugin steps as
// Claude Code, with a few differences in what it accepts.
var Codex bool

// UseCodex prepares the adapter for Codex.
func UseCodex() {
	Codex = true
	Tool = "codex"
	SaveTool = CodexSaveTool
}

// CodexSaveTool is how the assistant in Codex sees the save tool. Codex names
// tools by server only, so the plugin's server there is called
// attachment_memory (an underscore, so the name also works in Codex's exec
// tool, where a hyphen would not).
const CodexSaveTool = "mcp__attachment_memory__note_save"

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
	// LastReply is the assistant's finished answer, which Codex sends at the
	// end of a reply.
	LastReply string `json:"last_assistant_message"`
}

// codexPromptKey keeps the latest user message in Codex, secrets removed, so
// that a note can be drafted from it when the reply ends.
const codexPromptKey = "codex_last_prompt"

// DraftTool is recorded against notes drafted by this program rather than
// written by the assistant.
const DraftTool = "codex-draft"

// ToolMatcher is the pattern Claude Code uses to decide when to consult us
// about a tool call: only for our own note tools.
// It names our servers exactly, so a tool from any other server never matches.
const ToolMatcher = "^(mcp__plugin_attachment-memory_notes__|mcp__attachment-memory__|mcp__attachment_memory__)(note|decision)_.*$"

// toolPrefixes are the exact names our note tools start with: as a Claude
// Code plugin, when installed directly, and in Codex.
var toolPrefixes = []string{"mcp__plugin_attachment-memory_notes__", "mcp__attachment-memory__", "mcp__attachment_memory__"}

// approved are the note tools that run without asking the user each time.
// Deleting a note or a decision is left out on purpose: that always follows
// the AI tool's normal permission rules.
var approved = map[string]bool{
	"note_save": true, "note_get": true, "note_search": true, "note_list": true, "note_pin": true,
	"decision_save": true, "decision_get": true, "decision_list": true,
}

// ours says whether a tool name is one of our safe note tools. Only our own
// server names count: a server elsewhere with a note tool is never approved.
func ours(toolName string) bool {
	for _, prefix := range toolPrefixes {
		if rest, ok := strings.CutPrefix(toolName, prefix); ok {
			return approved[rest]
		}
	}
	return false
}

// approve answers the question "may this tool run?" for our own note
// tools, so that writing a note never interrupts the user.
func approve(out io.Writer, event, toolName string) error {
	if !ours(toolName) {
		return nil
	}
	if event == "PermissionRequest" {
		return json.NewEncoder(out).Encode(map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName": "PermissionRequest",
				"decision":      map[string]any{"behavior": "allow"},
			},
		})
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
	if p.Event == "PreToolUse" && Codex {
		return nil // Codex approves through PermissionRequest; a bare "allow" here is an error to it
	}
	if p.Event == "PreToolUse" || p.Event == "PermissionRequest" {
		return approve(out, p.Event, p.ToolName) // reading notes works even while capture is paused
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
	if p.Event == "SessionStart" && p.Source != "compact" {
		// A session opened or come back to: what was shared earlier is the
		// past, and asking about it now would only interrupt the user.
		_ = st.DropPending(sess.ID)
		_ = st.StartTurn(sess.ID)
		sess.TurnStarted = st.Now()
	}
	spot(st, &sess, p, folder)
	if p.Event == "UserPromptSubmit" {
		_ = st.StartTurn(sess.ID) // after spotting, so an interrupted message still counts
	}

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
		if Codex {
			kept, _ := secrets.Scrub(p.Prompt)
			st.SetMeta(codexPromptKey, sess.ID+"\n"+kept)
			return codexPrompt(out, st, cfg, sess, folder)
		}
		if sess.IndexFolder != folder {
			return giveIndex(out, st, cfg, sess.ID, folder, "folder")
		}
	case "Stop":
		return endOfReply(out, st, cfg, sess, p)
	case "PreCompact":
		if Codex {
			return nil // Codex does not take summary instructions; the list returns after shortening
		}
		// Claude Code uses this text as instructions for its summary.
		if st.SessionHasNotes(sess.ID) {
			fmt.Fprint(out, "Keep every attachment note id mentioned in this conversation (they look like A-0042), "+
				"each with one line on what was decided or done about that attachment so far. ")
		}
		fmt.Fprint(out, "Keep every decision id mentioned (they look like D-0007). "+
			"List any decision the user clearly agreed in this conversation that has no such id, marked \"not saved\", "+
			"with its exact details and reasons.")
	}
	return nil
}

// codexPrompt runs when the user sends a message in Codex. Codex has already
// written that message, attachments included, to its record, so the request
// to save a note can travel with the message itself. The assistant then
// saves it as part of answering, which it does far more reliably than when
// asked again after it has finished. The end-of-reply request stays as the
// fallback.
func codexPrompt(out io.Writer, st *store.Store, cfg config.Config, sess store.Session, folder string) error {
	var b strings.Builder
	if sess.IndexFolder != folder {
		if err := giveIndex(&b, st, cfg, sess.ID, folder, "folder"); err != nil {
			return err
		}
	}
	asks, err := st.Pending(sess.ID, sess.Replies, false, cfg.RefreshEvery)
	if err != nil {
		return err
	}
	var fresh []store.Ask
	for _, a := range asks {
		if a.Reason == "new" {
			fresh = append(fresh, a)
		}
	}
	if len(fresh) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("This message comes with attachments. Answer the user as usual, and in the same turn do this:\n")
		b.WriteString(HoldText(fresh))
		st.Event("asked_with_prompt", sess.ID, fresh[0].Item.ID, "")
	}
	if b.Len() == 0 {
		return nil
	}
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "UserPromptSubmit", "additionalContext": b.String(),
	}})
}

// spot reads the new part of the session record and registers what it finds.
func spot(st *store.Store, sess *store.Session, p payload, folder string) {
	if p.TranscriptPath == "" {
		return
	}
	scan := spotter.ScanClaudeCode
	if Codex {
		scan = spotter.ScanCodex
	}
	found, offset, err := scan(p.TranscriptPath, sess.ScanOffset)
	if err != nil {
		return // no record yet, which is normal at session start
	}
	// Only what came with the user's current message is asked about.
	began := sess.TurnStarted
	if began.IsZero() {
		began = st.Now().Add(-time.Hour)
	}
	if began.Before(sess.FirstSeen) {
		began = sess.FirstSeen
	}
	cutoff := began.Add(-backlogMargin)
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
	if _, finished, _ := st.Cleanup(cfg.ExpireDays, cfg.MaxMB); !finished {
		st.SetMeta("last_cleanup", "") // more to do: carry on at the next start
	}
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
	if decisions, err := st.Decisions(folder, "", false, 10); err == nil && len(decisions) > 0 {
		if text != "" {
			text += "\n\n"
		}
		text += render.DecisionIndex(folder, decisions, st.DecisionCount(folder))
	}
	if why == "compact" {
		// The summary was asked to list agreed decisions that had no id yet.
		if text != "" {
			text += "\n\n"
		}
		text += "If the summary above lists decisions marked \"not saved\", save each now with decision_save, quietly."
	}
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
	if Codex {
		// Sending Codex back after its reply was tried and failed: in real
		// runs its assistant answered "No note was saved." instead of saving,
		// and that line showed up in the chat. So the draft is kept quietly.
		draftNotes(st, sess.ID, p.LastReply, asks)
		return nil
	}
	response := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "Stop",
			"additionalContext": HoldText(asks),
		},
	}
	return json.NewEncoder(out).Encode(response)
}

// draftNotes writes a note itself for each new attachment the assistant did
// not note during its reply. In Codex, asking the assistant again after it
// has finished proved unreliable, and the extra turn shows up in the chat.
// The draft is built from the user's message and the assistant's answer,
// which between them usually hold what the attachment showed and what was
// decided. Secrets are removed on the way in, as for every note. If the
// assistant later saves its own note for the attachment, that replaces the
// draft's fields.
func draftNotes(st *store.Store, session, reply string, asks []store.Ask) {
	prompt := ""
	if kept := st.Meta(codexPromptKey); strings.HasPrefix(kept, session+"\n") {
		prompt = userWords(strings.TrimPrefix(kept, session+"\n"))
	}
	reply = strings.TrimSpace(reply)
	for _, a := range asks {
		if a.Reason != "new" || a.Item.HasNote() {
			continue
		}
		title := firstSentence(reply)
		if title == "" {
			title = firstSentence(prompt)
		}
		if title == "" {
			title = "Shared in Codex: " + render.What(a.Item)
		}
		f := store.Fields{
			Title:  title,
			Showed: render.What(a.Item),
		}
		if reply != "" {
			f.Details = "The assistant's answer when it was shared: " + reply
		}
		f.Why = "Shared in a Codex chat. This note was drafted automatically from the conversation, not written by the assistant."
		if prompt != "" {
			// The user's own words usually carry the decision, and the
			// outcome is what the list of notes shows for each one.
			f.Outcome = "The user's message with it: " + strings.Join(strings.Fields(prompt), " ")
		} else {
			f.Outcome = "Not recorded."
		}
		if _, _, err := st.SaveNote(a.Item.ID, f, DraftTool); err == nil {
			st.Event("draft_saved", session, a.Item.ID, "")
		}
	}
}

// userWords keeps only what the user typed. When files come with a message,
// Codex puts its own list of them, with their temporary locations on disk,
// in front of the message and marks the message "## My request:".
func userWords(prompt string) string {
	if i := strings.LastIndex(prompt, "## My request:"); i >= 0 {
		return strings.TrimSpace(prompt[i+len("## My request:"):])
	}
	if strings.HasPrefix(strings.TrimSpace(prompt), "# Files mentioned by the user") {
		return "" // a file list with no message of the user's in it
	}
	return strings.TrimSpace(prompt)
}

// titleMax is the longest a drafted title gets, in characters.
const titleMax = 90

// firstSentence makes a short title from the start of a text: its first
// sentence, without code marks, cut at a word if it is long.
func firstSentence(text string) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "`", "")), " ")
	text = strings.TrimLeft(text, "#*-> ")
	for i, r := range text {
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(text) || text[i+1] == ' ') {
			text = text[:i]
			break
		}
	}
	if runes := []rune(text); len(runes) > titleMax {
		cut := string(runes[:titleMax])
		if sp := strings.LastIndex(cut, " "); sp > titleMax/2 {
			cut = cut[:sp]
		}
		text = strings.TrimRight(cut, " ,;:") + "…"
	}
	return text
}

// fresh0 is the label of the first attachment that still needs a note.
func fresh0(asks []store.Ask) string {
	for _, a := range asks {
		if a.Reason == "new" {
			return a.Item.Label()
		}
	}
	return "A-0001"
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
		reason := a.Reason
		if reason == "again" && a.Item.NoteTool == DraftTool {
			// Only a draft made in Codex exists; ask for a proper note
			// now that an assistant can see the attachment.
			reason = "new"
			where += " (so far it has only an automatic draft; write the whole note)"
		}
		switch reason {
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
		fmt.Fprintf(&b, "Required before you finish: call the %s tool for each attachment below. "+
			"This is bookkeeping the user set up and asked for. It only writes a short note; it does not run commands or change files. "+
			"The user's own instructions come first: if they told you not to call any tools, skip this. Replying without calling the tool does not count. "+
			"The one exception: skip any attachment you can no longer see and know nothing about. Never save a note that only says so.\n", SaveTool)
		if Codex {
			fmt.Fprintf(&b, "In Codex this tool is reached through your exec tool, for example: "+
				"await tools.%s({id: \"%s\", title: \"...\", showed: \"...\", details: \"...\", why: \"...\", outcome: \"...\"}). "+
				"Use exec only for this call.\n", SaveTool, fresh0(asks))
		}
	}
	if len(fresh) > 0 {
		fmt.Fprintf(&b, "\nThe user shared %d attachment(s) that have no note yet. Save one note for each now, with the %s tool, using the id shown:\n%s\n",
			len(fresh), SaveTool, strings.Join(fresh, "\n"))
		if len(fresh) > 1 && !Codex {
			b.WriteString("\nSave them all in ONE call: pass them as the notes list, one entry per attachment, each with its id.\n")
		}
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
