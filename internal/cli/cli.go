// Package cli is the command a person runs in a terminal.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"attachment-memory/internal/config"
	"attachment-memory/internal/hook"
	"attachment-memory/internal/mcp"
	"attachment-memory/internal/render"
	"attachment-memory/internal/store"
)

const usage = `Attachment Memory ` + config.Version + ` — notes for what you paste into AI coding tools.

Your notes
  list [--all]                 Notes for this project (or every project)
  show A-0042                  One note in full
  search WORDS [--all]         Notes containing all the words
  pin A-0042 | unpin A-0042    Keep a note from expiring, or let it expire
  delete A-0042                Delete one note, its fingerprint and history
  delete --folder DIR          Delete everything filed under a folder
  delete --everything          Delete every note
  export [--all] [--json] [--out FILE]
                               Write notes out as readable text or data

Decisions agreed with your assistants
  decisions [--all] [--history]
                               Current decisions for this project (or every project)
  decisions show D-0007        One decision in full, with its reasons
  decisions delete D-0007      Delete one decision
  decisions file on | off      Keep a DECISIONS.md in this project, readable by any AI tool

How it is doing
  stats [--all]                Capture rate and other numbers
  doctor                       Check that everything is connected

Control
  pause | resume               Stop or restart capturing
  exclude DIR | include DIR    Never capture in a folder, or allow it again
  setup claude-code            Connect to Claude Code
  remove claude-code           Disconnect from Claude Code (notes are kept)

Everything stays on this computer. Nothing is uploaded.
`

// Main runs one command and returns the process exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	cmd, rest := args[0], args[1:]

	// The two commands run by AI tools, not by people.
	switch cmd {
	case "hook":
		runHook(rest, stdin, stdout)
		return 0 // always: a fault here must never break a session
	case "mcp":
		st, err := store.Open(config.StorePath())
		if err != nil {
			fmt.Fprintln(stderr, "attachment-memory:", err)
			return 1
		}
		defer st.Close()
		server := &mcp.Server{Store: st, Folder: startedIn(), Tool: os.Getenv("AM_TOOL")}
		if err := server.Serve(stdin, stdout); err != nil {
			return 1
		}
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(stdout, config.Version)
		return 0
	}

	if cmd == "save" {
		st, err := store.Open(config.StorePath())
		if err == nil {
			defer st.Close()
			err = saveFromShell(rest, stdin, stdout, st)
		}
		if err != nil {
			fmt.Fprintln(stderr, "attachment-memory:", err)
			return 1
		}
		return 0
	}

	if err := run(cmd, rest, stdout); err != nil {
		fmt.Fprintln(stderr, "attachment-memory:", err)
		return 1
	}
	return 0
}

func runHook(args []string, stdin io.Reader, stdout io.Writer) {
	defer func() {
		if r := recover(); r != nil {
			logError(fmt.Errorf("unexpected fault: %v", r))
		}
	}()
	if len(args) == 0 || (args[0] != "claude-code" && args[0] != "codex") {
		return
	}
	// The plugin's steps are shared by Claude Code and Codex. Codex, unlike
	// Claude Code, tells its plugin steps where the plugin lives in PLUGIN_ROOT.
	switch {
	case args[0] == "codex" || os.Getenv("PLUGIN_ROOT") != "":
		hook.UseCodex()
	case len(args) > 1 && args[1] == "--plugin":
		hook.SaveTool = hook.PluginSaveTool
	case pluginEnabled():
		return // the plugin does this job; never answer twice
	}
	st, err := store.Open(config.StorePath())
	if err != nil {
		logError(err)
		return
	}
	defer st.Close()
	hook.Bin, _ = selfPath()
	if err := hook.Run(stdin, stdout, st, config.Load()); err != nil {
		logError(err)
	}
}

// saveFromShell writes a note from JSON on standard input. It is the
// fallback the assistant uses when the note tools are not loaded.
func saveFromShell(args []string, stdin io.Reader, out io.Writer, st *store.Store) error {
	id, err := oneID(args)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		return err
	}
	var fields struct {
		Title, Showed, Details, Why, Outcome string
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return fmt.Errorf("the note must be one JSON object on standard input with title, showed, details, why and outcome: %v", err)
	}
	item, created, err := st.SaveNote(id, store.Fields{
		Title: fields.Title, Showed: fields.Showed, Details: fields.Details, Why: fields.Why, Outcome: fields.Outcome,
	}, hook.Tool+"-shell")
	if err != nil {
		return err
	}
	verb := "updated"
	if created {
		verb = "saved"
	}
	fmt.Fprintf(out, "Note %s %s.\n", item.Label(), verb)
	return nil
}

func logError(err error) {
	_ = os.MkdirAll(config.Home(), 0o700)
	file, openErr := os.OpenFile(filepath.Join(config.Home(), "errors.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if openErr != nil {
		return
	}
	defer file.Close()
	fmt.Fprintf(file, "%s %v\n", time.Now().Format(time.RFC3339), err)
}

// flags pulls --name options out of the arguments, wherever they appear.
type flags struct {
	bools  map[string]bool
	values map[string]string
	rest   []string
}

func parse(args []string, withValue ...string) flags {
	f := flags{bools: map[string]bool{}, values: map[string]string{}}
	takes := map[string]bool{}
	for _, name := range withValue {
		takes[name] = true
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			f.rest = append(f.rest, arg)
			continue
		}
		name := strings.TrimPrefix(arg, "--")
		if eq := strings.Index(name, "="); eq >= 0 {
			f.values[name[:eq]] = name[eq+1:]
			continue
		}
		if takes[name] && i+1 < len(args) {
			f.values[name] = args[i+1]
			i++
			continue
		}
		f.bools[name] = true
	}
	return f
}

// startedIn is the project the note server was started in, or "" when that is
// the plugin's own folder, which is where Codex starts it.
func startedIn() string {
	cwd, _ := os.Getwd()
	if _, err := os.Stat(filepath.Join(cwd, ".codex-plugin", "mcp.json")); err == nil {
		return ""
	}
	return config.ProjectFolder(cwd)
}

func here() string {
	cwd, _ := os.Getwd()
	return config.ProjectFolder(cwd)
}

func absFolder(dir string) string {
	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home + dir[1:]
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return dir
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// scope is the folder to act on: "" for every project.
func scope(f flags) string {
	switch {
	case f.bools["all"]:
		return ""
	case f.values["folder"] != "":
		return absFolder(f.values["folder"])
	default:
		return here()
	}
}

func scopeName(folder string) string {
	if folder == "" {
		return "every project"
	}
	return render.ShortFolder(folder)
}

func run(cmd string, args []string, out io.Writer) error {
	switch cmd {
	case "setup":
		return setup(args, out)
	case "remove":
		return remove(args, out)
	case "pause", "resume":
		cfg := config.Load()
		cfg.Paused = cmd == "pause"
		if err := config.Save(cfg); err != nil {
			return err
		}
		if cfg.Paused {
			fmt.Fprintln(out, "Paused. Nothing will be captured until you run: attachment-memory resume")
		} else {
			fmt.Fprintln(out, "Capturing again.")
		}
		return nil
	case "exclude", "include":
		if len(args) != 1 {
			return fmt.Errorf("usage: attachment-memory %s DIR", cmd)
		}
		dir := absFolder(args[0])
		cfg := config.Load()
		var kept []string
		for _, ex := range cfg.Exclude {
			if ex != dir {
				kept = append(kept, ex)
			}
		}
		if cmd == "exclude" {
			kept = append(kept, dir)
		}
		cfg.Exclude = kept
		if err := config.Save(cfg); err != nil {
			return err
		}
		if cmd == "exclude" {
			fmt.Fprintf(out, "Nothing will be captured in %s or the folders inside it.\nNotes already made there are kept. To remove them: attachment-memory delete --folder %s\n",
				render.ShortFolder(dir), dir)
		} else {
			fmt.Fprintf(out, "Capturing in %s again.\n", render.ShortFolder(dir))
		}
		return nil
	}

	st, err := store.Open(config.StorePath())
	if err != nil {
		return err
	}
	defer st.Close()

	switch cmd {
	case "list":
		f := parse(args, "folder")
		folder := scope(f)
		items, err := st.List(folder, !f.bools["unnoted"], 0)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Fprintf(out, "No notes for %s.\n", scopeName(folder))
			return nil
		}
		fmt.Fprintf(out, "%d note(s) for %s:\n", len(items), scopeName(folder))
		for _, it := range items {
			line := render.IndexLine(it)
			if !it.HasNote() {
				line = fmt.Sprintf("%s · %s · %s · (no note) %s", it.Label(), it.LastSeen.Local().Format("2 Jan"), it.Kind, render.What(it))
			}
			if folder == "" {
				line += "  [" + render.ShortFolder(it.Folder) + "]"
			}
			fmt.Fprintln(out, line)
		}
		return nil

	case "decisions":
		return decisions(st, args, out)

	case "show":
		id, err := oneID(args)
		if err != nil {
			return err
		}
		item, err := st.Open(id, "user")
		if err != nil {
			return err
		}
		fmt.Fprint(out, render.Full(item))
		return nil

	case "search":
		f := parse(args, "folder")
		if len(f.rest) == 0 {
			return errors.New("usage: attachment-memory search WORDS [--all]")
		}
		folder := scope(f)
		items, err := st.Search(strings.Join(f.rest, " "), folder, 50)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Fprintf(out, "Nothing found in %s.\n", scopeName(folder))
			return nil
		}
		for _, it := range items {
			line := render.IndexLine(it)
			if folder == "" {
				line += "  [" + render.ShortFolder(it.Folder) + "]"
			}
			fmt.Fprintln(out, line)
		}
		return nil

	case "pin", "unpin":
		id, err := oneID(args)
		if err != nil {
			return err
		}
		if err := st.Pin(id, cmd == "pin"); err != nil {
			return err
		}
		if cmd == "pin" {
			fmt.Fprintf(out, "%s is pinned and will not expire.\n", store.Label(id))
		} else {
			fmt.Fprintf(out, "%s is no longer pinned.\n", store.Label(id))
		}
		return nil

	case "delete":
		f := parse(args, "folder")
		switch {
		case f.bools["everything"]:
			n, err := st.DeleteFolder("")
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Deleted all %d note(s), with their fingerprints and history, and every decision.\n", n)
		case f.values["folder"] != "":
			dir := absFolder(f.values["folder"])
			n, err := st.DeleteFolder(dir)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Deleted %d note(s) and the decisions filed under %s.\n", n, render.ShortFolder(dir))
		default:
			id, err := oneID(f.rest)
			if err != nil {
				return err
			}
			if err := st.Delete(id); err != nil {
				return err
			}
			fmt.Fprintf(out, "Deleted %s, with its fingerprint and history.\n", store.Label(id))
		}
		return nil

	case "export":
		f := parse(args, "folder", "out")
		items, err := st.List(scope(f), true, 0)
		if err != nil {
			return err
		}
		decided, err := st.Decisions(scope(f), "", true, 0)
		if err != nil {
			return err
		}
		var data []byte
		if f.bools["json"] {
			data, err = json.MarshalIndent(append(exportRows(items), decisionRows(decided)...), "", "  ")
			if err != nil {
				return err
			}
			data = append(data, '\n')
		} else {
			var b strings.Builder
			fmt.Fprintf(&b, "# Attachment notes for %s\n\nExported %s. %d note(s).\n", scopeName(scope(f)),
				time.Now().Format("2 Jan 2006 15:04"), len(items))
			for _, it := range items {
				b.WriteString("\n---\n\n")
				b.WriteString(render.Full(it))
			}
			if len(decided) > 0 {
				fmt.Fprintf(&b, "\n---\n\n# Decisions (%d)\n", len(decided))
				for _, d := range decided {
					b.WriteString("\n---\n\n")
					b.WriteString(render.DecisionFull(d))
				}
			}
			data = []byte(b.String())
		}
		if path := f.values["out"]; path != "" {
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return err
			}
			fmt.Fprintf(out, "Wrote %d note(s) and %d decision(s) to %s\n", len(items), len(decided), path)
			return nil
		}
		_, err = out.Write(data)
		return err

	case "stats":
		f := parse(args, "folder")
		folder := scope(f)
		stats, err := st.Stats(folder)
		if err != nil {
			return err
		}
		printStats(out, stats, folder, config.Load())
		return nil

	case "doctor":
		return doctor(out, st)
	}
	return fmt.Errorf("unknown command %q. Run attachment-memory help", cmd)
}

func oneID(args []string) (int64, error) {
	if len(args) != 1 {
		return 0, errors.New("give one note id, like A-0042")
	}
	return store.ParseLabel(args[0])
}

type exportRow struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	MediaType   string     `json:"media_type,omitempty"`
	Name        string     `json:"name,omitempty"`
	URL         string     `json:"url,omitempty"`
	Bytes       int64      `json:"bytes,omitempty"`
	Width       int        `json:"width,omitempty"`
	Height      int        `json:"height,omitempty"`
	Fingerprint string     `json:"fingerprint"`
	Folder      string     `json:"folder"`
	Title       string     `json:"title"`
	Showed      string     `json:"showed"`
	Details     string     `json:"details"`
	Why         string     `json:"why"`
	Outcome     string     `json:"outcome"`
	Tool        string     `json:"tool,omitempty"`
	Session     string     `json:"session,omitempty"`
	FirstSeen   time.Time  `json:"first_seen"`
	NoteUpdated *time.Time `json:"note_updated,omitempty"`
	TimesSeen   int        `json:"times_seen"`
	Pinned      bool       `json:"pinned"`
}

func exportRows(items []store.Item) []exportRow {
	rows := make([]exportRow, 0, len(items))
	for _, it := range items {
		rows = append(rows, exportRow{
			ID: it.Label(), Kind: it.Kind, MediaType: it.MediaType, Name: it.Name, URL: it.URL,
			Bytes: it.Bytes, Width: it.Width, Height: it.Height, Fingerprint: it.Fingerprint, Folder: it.Folder,
			Title: it.Title, Showed: it.Showed, Details: it.Details, Why: it.Why, Outcome: it.Outcome,
			Tool: it.NoteTool, Session: it.NoteSession, FirstSeen: it.FirstSeen, NoteUpdated: it.NoteUpdated,
			TimesSeen: it.TimesSeen, Pinned: it.Pinned,
		})
	}
	return rows
}

func printStats(out io.Writer, st store.Stats, folder string, cfg config.Config) {
	fmt.Fprintf(out, "Attachment Memory — %s\n", scopeName(folder))
	if rate := st.CaptureRate(); rate < 0 {
		fmt.Fprintln(out, "Capture rate: no attachments seen yet")
	} else {
		fmt.Fprintf(out, "Capture rate: %.0f%% (%d of %d attachments have a note)\n", rate, st.Noted, st.Spotted)
	}
	fmt.Fprintf(out, "Still being asked for: %d · Missed: %d\n", st.Waiting, st.Missed)
	if st.Backlog > 0 {
		fmt.Fprintf(out, "Already in sessions before install, not counted: %d\n", st.Backlog)
	}
	if st.Noted > 0 {
		fmt.Fprintf(out, "Typical time from paste to note: %d s\n", st.MedianSeconds)
	}
	fmt.Fprintf(out, "Notes updated after arrival: %d\n", st.Updated)
	fmt.Fprintf(out, "Notes opened again later: %d\n", st.Recalled)
	fmt.Fprintf(out, "Secrets removed: %d · Expired: %d · Pinned: %d\n", st.SecretsRemoved, st.Expired, st.Pinned)
	fmt.Fprintf(out, "Store size: %s of %d MB\n", render.Size(st.SizeBytes), cfg.MaxMB)
	if cfg.Paused {
		fmt.Fprintln(out, "Capture is PAUSED. Run: attachment-memory resume")
	}
}

func decisions(st *store.Store, args []string, out io.Writer) error {
	f := parse(args, "folder")
	sub := ""
	if len(f.rest) > 0 {
		sub = f.rest[0]
	}
	switch sub {
	case "":
		folder := scope(f)
		list, err := st.Decisions(folder, "", f.bools["history"], 0)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintf(out, "No decisions for %s.\n", scopeName(folder))
			return nil
		}
		fmt.Fprintf(out, "%d decision(s) for %s:\n", len(list), scopeName(folder))
		for _, d := range list {
			line := render.DecisionLine(d)
			if folder == "" {
				line += "  [" + render.ShortFolder(d.Folder) + "]"
			}
			fmt.Fprintln(out, line)
		}
		return nil
	case "show", "delete":
		if len(f.rest) != 2 {
			return fmt.Errorf("usage: attachment-memory decisions %s D-0007", sub)
		}
		id, err := store.ParseDecisionLabel(f.rest[1])
		if err != nil {
			return err
		}
		d, err := st.GetDecision(id)
		if err != nil {
			return err
		}
		if sub == "show" {
			fmt.Fprint(out, render.DecisionFull(d))
			return nil
		}
		if err := st.DeleteDecision(id); err != nil {
			return err
		}
		if config.Load().WantsDecisionsFile(d.Folder) {
			_ = render.WriteDecisionsFile(st, d.Folder)
		}
		fmt.Fprintf(out, "%s was deleted.\n", d.Label())
		return nil
	case "file":
		if len(f.rest) != 2 || (f.rest[1] != "on" && f.rest[1] != "off") {
			return errors.New("usage: attachment-memory decisions file on | off")
		}
		folder := here()
		if f.values["folder"] != "" {
			folder = absFolder(f.values["folder"])
		}
		on := f.rest[1] == "on"
		cfg := config.Load()
		cfg.SetDecisionsFile(folder, on)
		if err := config.Save(cfg); err != nil {
			return err
		}
		target := filepath.Join(folder, render.DecisionsFileName)
		if !on {
			fmt.Fprintf(out, "%s is no longer kept up to date. The file itself was left in place: delete it yourself if you like.\n", target)
			return nil
		}
		if err := render.WriteDecisionsFile(st, folder); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s now lists this project's decisions and is kept up to date.\n", target)
		fmt.Fprintln(out, "Any AI tool can read it. It lives in your project, so it will be committed unless you ignore it.")
		return nil
	}
	return fmt.Errorf("unknown decisions command %q", sub)
}

// decisionRows exports decisions in the same shape as notes, with kind
// "decision" and the status in outcome.
func decisionRows(decisions []store.Decision) []exportRow {
	rows := make([]exportRow, 0, len(decisions))
	for _, d := range decisions {
		updated := d.Updated
		rows = append(rows, exportRow{
			ID: d.Label(), Kind: "decision", Folder: d.Folder, Title: d.Title, Details: d.Details, Why: d.Why,
			Outcome: d.Status, Tool: d.Tool, Session: d.Session, FirstSeen: d.Created, NoteUpdated: &updated,
		})
	}
	return rows
}
