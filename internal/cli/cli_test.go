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
	for _, event := range hookEvents {
		groups := parsed.Hooks[event]
		if len(groups) == 0 || !isOurs(groups[len(groups)-1].Hooks[0].Command) {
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
	if strings.Count(string(twice), hookArgs) != len(hookEvents) {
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
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), hookArgs) {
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
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || rows[0]["details"] != "ERROR 4471 on vol-7" {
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
