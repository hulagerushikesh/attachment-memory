package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"attachment-memory/internal/config"
	"attachment-memory/internal/hook"
	"attachment-memory/internal/ojson"
	"attachment-memory/internal/store"
)

// A settings file shaped like a real one: other hooks, other keys, and
// escaped quotes that must come back byte for byte.
const existingSettings = `{
  "attribution": {
    "commit": "",
    "pr": ""
  },
  "model": "opus",
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"/usr/local/bin/node\" \"/home/me/.claude/hooks/other.js\"",
            "timeout": 5,
            "statusMessage": "Loading <other> & more..."
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "\"bash\" \"/home/me/.claude/hooks/reminder.sh\"",
            "timeout": 10
          }
        ]
      }
    ]
  },
  "enableWorkflows": true,
  "ratio": 0.25,
  "nothing": null,
  "empty": {},
  "list": []
}
`

func sandbox(t *testing.T) (claude string, run func(args ...string) (string, int)) {
	t.Helper()
	dir := t.TempDir()
	claude = filepath.Join(dir, "claude")
	os.MkdirAll(claude, 0o700)
	t.Setenv("AM_HOME", filepath.Join(dir, "am"))
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("AM_SELF_PATH", "/opt/attachment-memory/bin/attachment-memory")
	t.Setenv("AM_CLAUDE_BIN", "/usr/bin/true") // stands in for Claude Code's own command
	project := filepath.Join(dir, "project")
	os.MkdirAll(filepath.Join(project, ".git"), 0o700)
	t.Chdir(project)
	run = func(args ...string) (string, int) {
		var out, errOut bytes.Buffer
		code := Main(args, strings.NewReader(""), &out, &errOut)
		return out.String() + errOut.String(), code
	}
	return claude, run
}

// countOurs counts our steps in a settings file, in whichever shape this
// system writes them.
func countOurs(t *testing.T, data []byte) int {
	t.Helper()
	doc, err := ojson.Parse(data)
	if err != nil {
		t.Fatalf("settings are not valid JSON: %v", err)
	}
	n := 0
	if hooks := doc.Get("hooks"); hooks != nil {
		for _, m := range hooks.Members {
			for _, group := range m.Val.Items {
				for _, entry := range group.Get("hooks").Items {
					if isOurEntry(entry) {
						n++
					}
				}
			}
		}
	}
	return n
}

func TestSettingsRoundTripUnchanged(t *testing.T) {
	doc, err := ojson.Parse([]byte(existingSettings))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(ojson.Marshal(doc)); got != existingSettings {
		t.Errorf("reading and writing changed the file:\n%s", got)
	}
}

func TestSetupThenRemoveRestoresSettingsExactly(t *testing.T) {
	claude, run := sandbox(t)
	path := filepath.Join(claude, "settings.json")
	os.WriteFile(path, []byte(existingSettings), 0o600)

	if out, code := run("setup", "claude-code"); code != 0 {
		t.Fatalf("setup failed: %s", out)
	}
	after, _ := os.ReadFile(path)
	var parsed struct {
		Model string `json:"model"`
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(after, &parsed); err != nil {
		t.Fatalf("settings are no longer valid JSON: %v", err)
	}
	if n := countOurs(t, after); n != len(hookEvents) {
		t.Errorf("%d steps of ours, want one per event (%d)", n, len(hookEvents))
	}
	for _, event := range hookEvents {
		if len(parsed.Hooks[event]) == 0 {
			t.Errorf("no step added for %s", event)
		}
	}
	if len(parsed.Hooks["SessionStart"]) != 2 || len(parsed.Hooks["Stop"]) != 2 {
		t.Error("the user's own steps were not kept beside ours")
	}
	if len(parsed.Permissions.Allow) != 0 {
		t.Errorf("setup should not touch the user's permission rules: %v", parsed.Permissions.Allow)
	}
	if !strings.Contains(string(after), `"matcher": "`+hook.ToolMatcher+`"`) {
		t.Error("the tool-approval step is not limited to our own note tools")
	}
	if !strings.Contains(string(after), `"model": "opus"`) || strings.Index(string(after), `"attribution"`) > strings.Index(string(after), `"model"`) {
		t.Error("the user's keys were reordered")
	}
	backups, _ := filepath.Glob(path + ".before-attachment-memory-*")
	if len(backups) != 1 {
		t.Fatalf("%d backups, want 1", len(backups))
	}
	if saved, _ := os.ReadFile(backups[0]); string(saved) != existingSettings {
		t.Error("the backup is not the original file")
	}

	// Running setup again must not add anything twice.
	run("setup", "claude-code")
	twice, _ := os.ReadFile(path)
	if countOurs(t, twice) != len(hookEvents) {
		t.Error("setup twice duplicated entries")
	}

	if out, code := run("remove", "claude-code"); code != 0 {
		t.Fatalf("remove failed: %s", out)
	}
	restored, _ := os.ReadFile(path)
	if string(restored) != existingSettings {
		t.Errorf("remove did not restore the original settings:\n%s", restored)
	}
}

func TestSetupWorksWithNoSettingsFileAndRefusesBrokenOnes(t *testing.T) {
	claude, run := sandbox(t)
	path := filepath.Join(claude, "settings.json")
	if out, code := run("setup", "claude-code"); code != 0 {
		t.Fatalf("setup with no settings file failed: %s", out)
	}
	if data, _ := os.ReadFile(path); countOurs(t, data) != len(hookEvents) {
		t.Error("settings file was not created")
	}

	os.WriteFile(path, []byte("{ this is not json"), 0o600)
	out, code := run("setup", "claude-code")
	if code == 0 || !strings.Contains(out, "left untouched") {
		t.Errorf("setup should refuse a broken settings file: %s", out)
	}
	if data, _ := os.ReadFile(path); string(data) != "{ this is not json" {
		t.Error("a broken settings file was modified")
	}
}

func seed(t *testing.T) store.Item {
	t.Helper()
	st, err := store.Open(config.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.GetSession("s1", "test")
	item, _, err := st.RecordSighting(store.Spotted{
		Kind: "picture", MediaType: "image/png", Fingerprint: "fp1", Bytes: 2048,
		MessageTime: "2026-11-28T10:00:00Z", Position: 1,
	}, here(), "s1", "test", false)
	if err != nil {
		t.Fatal(err)
	}
	item, _, err = st.SaveNote(item.ID, store.Fields{
		Title: "Disk quota error", Showed: "A red dialog", Details: "ERROR 4471 on vol-7", Outcome: "Quota raised",
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestTheCommandsAPersonUses(t *testing.T) {
	_, run := sandbox(t)
	item := seed(t)
	label := item.Label()

	check := func(want string, args ...string) {
		t.Helper()
		out, code := run(args...)
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("%v: exit %d, expected %q in:\n%s", args, code, want, out)
		}
	}
	check("Disk quota error", "list")
	check("ERROR 4471 on vol-7", "show", label)
	check(label, "search", "4471")
	check(label, "search", "4471", "--all")
	check("Nothing found", "search", "zebra")
	check("pinned", "pin", label)
	check("(pinned)", "list")
	check("no longer pinned", "unpin", label)
	check("Capture rate: 100%", "stats")
	check("Capture rate: 100%", "stats", "--all")
	check("# Attachment notes", "export")
	check("Paused", "pause")
	check("PAUSED", "stats")
	check("Capturing again", "resume")
	check("Nothing will be captured", "exclude", ".")
	check("Capturing in", "include", ".")
	check("notes for what you paste", "help")
	check(config.Version, "version")

	out, _ := run("export", "--json")
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) < 1 || rows[0]["details"] != "ERROR 4471 on vol-7" {
		t.Errorf("data export is wrong: %v\n%s", err, out)
	}

	target := filepath.Join(t.TempDir(), "notes.md")
	check("Wrote 1 note", "export", "--out", target)
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), "ERROR 4471") {
		t.Error("export file lacks the note")
	}

	if out, code := run("show", "A-9999"); code == 0 {
		t.Errorf("showing a missing note should fail: %s", out)
	}
	if out, code := run("frobnicate"); code == 0 || !strings.Contains(out, "unknown command") {
		t.Errorf("unknown command: %s", out)
	}

	// Decisions: listed, shown, exported, kept in DECISIONS.md only when asked.
	func() {
		st, _ := store.Open(config.StorePath())
		defer st.Close()
		st.SaveDecision(store.DecisionFields{Title: "Raise the vol-7 quota to 80 GB", Why: "uploads hit 62 GB"}, here(), "s1", "test")
	}()
	check("D-0001", "decisions")
	check("uploads hit 62 GB", "decisions", "show", "D-0001")
	check("# Decisions (1)", "export")
	if _, err := os.Stat(filepath.Join(here(), "DECISIONS.md")); err == nil {
		t.Error("DECISIONS.md exists before it was asked for")
	}
	check("kept up to date", "decisions", "file", "on")
	if data, _ := os.ReadFile(filepath.Join(here(), "DECISIONS.md")); !strings.Contains(string(data), "80 GB") {
		t.Errorf("DECISIONS.md lacks the decision:\n%s", data)
	}
	check("no longer kept up to date", "decisions", "file", "off")
	os.Remove(filepath.Join(here(), "DECISIONS.md"))
	check("D-0001 was deleted", "decisions", "delete", "D-0001")
	check("No decisions", "decisions")

	check("Deleted "+label, "delete", label)
	check("No notes", "list")
	seed(t)
	check("Deleted all 1 note", "delete", "--everything")
	check("No notes", "list", "--all")
}

func TestHookCommandNeverFailsTheSession(t *testing.T) {
	_, _ = sandbox(t)
	for _, input := range []string{"", "garbage", `{"hook_event_name":"Stop","session_id":"s","cwd":"/nonexistent/place"}`} {
		var out, errOut bytes.Buffer
		if code := Main([]string{"hook", "claude-code"}, strings.NewReader(input), &out, &errOut); code != 0 {
			t.Errorf("input %q: exit %d", input, code)
		}
		if out.Len() != 0 {
			t.Errorf("input %q: printed %q", input, out.String())
		}
	}
	var out bytes.Buffer
	if code := Main([]string{"hook", "some-other-tool"}, strings.NewReader("{}"), &out, &out); code != 0 || out.Len() != 0 {
		t.Error("an unknown tool name must be ignored quietly")
	}
}

func TestSavingANoteFromAShell(t *testing.T) {
	_, run := sandbox(t)
	item := seed(t)
	save := func(input string, args ...string) (string, int) {
		var out bytes.Buffer
		code := Main(append([]string{"save"}, args...), strings.NewReader(input), &out, &out)
		return out.String(), code
	}
	out, code := save(`{"outcome":"Fixed. password: hunter2hunter2"}`, item.Label())
	if code != 0 || !strings.Contains(out, "updated") {
		t.Fatalf("save from a shell failed: %s", out)
	}
	shown, _ := run("show", item.Label())
	if !strings.Contains(shown, "Fixed.") || strings.Contains(shown, "hunter2") || !strings.Contains(shown, "ERROR 4471") {
		t.Errorf("the shell path must update, keep other fields and remove secrets:\n%s", shown)
	}
	if out, code := save("not json", item.Label()); code == 0 {
		t.Errorf("bad input accepted: %s", out)
	}
	if out, code := save(`{"title":"x"}`, "A-9999"); code == 0 {
		t.Errorf("unknown id accepted: %s", out)
	}
}

// A Windows install writes the program path and its arguments apart.
// Remove must recognise that shape too.
func TestRemoveRecognisesTheWindowsShape(t *testing.T) {
	claude, run := sandbox(t)
	path := filepath.Join(claude, "settings.json")
	withOurs := `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "C:\\Users\\me\\.attachment-memory\\bin\\attachment-memory.exe",
            "args": ["hook", "claude-code"],
            "timeout": 15
          }
        ]
      }
    ]
  },
  "model": "opus"
}
`
	os.WriteFile(path, []byte(withOurs), 0o600)
	if out, code := run("remove", "claude-code"); code != 0 || !strings.Contains(out, "Removed") {
		t.Fatalf("remove did not find the Windows-shaped step: %s", out)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "attachment-memory") || !strings.Contains(string(data), `"model": "opus"`) {
		t.Errorf("wrong result:\n%s", data)
	}
}

// When the plugin is installed it does the whole job: setup adds nothing,
// and steps left over from an earlier setup stay silent so nothing runs twice.
func TestThePluginTakesPrecedence(t *testing.T) {
	claude, run := sandbox(t)
	path := filepath.Join(claude, "settings.json")
	if out, code := run("setup", "claude-code"); code != 0 {
		t.Fatal(out)
	}
	data, _ := os.ReadFile(path)
	doc, _ := ojson.Parse(data)
	plugins := ojson.Object()
	plugins.Set("attachment-memory@attachment-memory", &ojson.Value{Scalar: true})
	doc.Set("enabledPlugins", plugins)
	os.WriteFile(path, ojson.Marshal(doc), 0o600)

	project, _ := os.Getwd()
	event, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "mcp__attachment-memory__note_save", "session_id": "s", "cwd": project})
	var out bytes.Buffer
	Main([]string{"hook", "claude-code"}, bytes.NewReader(event), &out, &out)
	if out.Len() != 0 {
		t.Errorf("the settings step answered although the plugin is installed: %s", out.String())
	}
	out.Reset()
	plugin, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": hook.PluginSaveTool, "session_id": "s", "cwd": project})
	Main([]string{"hook", "claude-code", "--plugin"}, bytes.NewReader(plugin), &out, &out)
	if !strings.Contains(out.String(), `"allow"`) {
		t.Errorf("the plugin step did not approve its own save tool: %q", out.String())
	}

	if out, _ := run("setup", "claude-code"); !strings.Contains(out, "plugin is already installed") {
		t.Errorf("setup should step aside for the plugin: %s", out)
	}
	if out, code := run("doctor"); code != 0 || !strings.Contains(out, "through the Attachment Memory plugin") {
		t.Errorf("doctor with the plugin:\n%s", out)
	}
}

func TestDoctorReportsWhatIsMissing(t *testing.T) {
	_, run := sandbox(t)
	out, code := run("doctor")
	if code == 0 || !strings.Contains(out, "setup claude-code") {
		t.Errorf("doctor should point to setup before install:\n%s", out)
	}
	run("setup", "claude-code")
	out, code = run("doctor")
	if code != 0 || !strings.Contains(out, "Everything is connected") {
		t.Errorf("doctor after setup:\n%s", out)
	}
}
