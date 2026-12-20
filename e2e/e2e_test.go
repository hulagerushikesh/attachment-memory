//go:build e2e

// Package e2e is the proof: it drives the real Claude Code program with
// pictures it draws itself, and checks that a brand-new session knows what
// an earlier session was shown. No person is involved.
//
// Run:  go test -tags e2e ./e2e/ -v -timeout 30m
//
// It uses a small amount of Claude allowance on the smallest model. It
// works in temporary folders and never touches the real store or settings.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"attachment-memory/internal/hook"
	"attachment-memory/internal/store"
	"attachment-memory/internal/testkit"
)

const secretKey = "sk-live-Qm7Xa29LpT4vKc81ZrWd55"

type lab struct {
	t       *testing.T
	claude  string
	bin     string
	home    string
	project string
	mcp     string
	args    []string // how Claude Code is started for this route
	env     []string // extra settings for the program, beyond its store
}

func findClaude(t *testing.T) string {
	if path := os.Getenv("AM_CLAUDE_BIN"); path != "" {
		return path
	}
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	matches, _ := filepath.Glob(filepath.Join(home, ".vscode", "extensions", "anthropic.claude-code-*", "resources", "native-binary", "claude"))
	sort.Strings(matches)
	if len(matches) == 0 {
		t.Skip("Claude Code was not found on this machine")
	}
	return matches[len(matches)-1]
}

func newLab(t *testing.T) *lab {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &lab{
		t: t, claude: findClaude(t),
		bin:     filepath.Join(root, "bin", "attachment-memory"),
		home:    filepath.Join(root, "home"),
		project: filepath.Join(root, "project"),
		mcp:     filepath.Join(root, "mcp.json"),
	}
	build := exec.Command("go", "build", "-o", l.bin, "../cmd/attachment-memory")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the program: %v\n%s", err, out)
	}
	l.makeProject(l.project)

	server, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"attachment-memory": map[string]any{"command": l.bin, "args": []string{"mcp"}, "env": map[string]string{"AM_HOME": l.home}},
	}})
	if err := os.WriteFile(l.mcp, server, 0o600); err != nil {
		t.Fatal(err)
	}
	l.args = []string{"--setting-sources", "project", "--mcp-config", l.mcp, "--strict-mcp-config"}
	return l
}

// makeProject creates a project folder wired to the freshly built program,
// exactly as an install would wire the user's own settings.
func (l *lab) makeProject(dir string) {
	l.t.Helper()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o700)
	os.MkdirAll(filepath.Join(dir, ".claude"), 0o700)
	step := map[string]any{"hooks": []any{map[string]any{
		// An empty settings folder for our program only, so a copy of the
		// plugin installed on this machine doesn't make these steps stand
		// aside (Claude Code itself runs with project settings only).
		"type": "command", "command": `CLAUDE_CONFIG_DIR="` + filepath.Join(filepath.Dir(l.home), "no-claude-settings") + `" "` + l.bin + `" hook claude-code`, "timeout": 15,
	}}}
	approval := map[string]any{"matcher": hook.ToolMatcher, "hooks": step["hooks"]}
	settings, _ := json.MarshalIndent(map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{step}, "UserPromptSubmit": []any{step}, "Stop": []any{step}, "PreCompact": []any{step},
			"PreToolUse": []any{approval},
		},
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), settings, 0o600); err != nil {
		l.t.Fatal(err)
	}
}

type reply struct {
	Session string
	Text    string
	Raw     string
}

// ask runs one Claude Code session turn. resume continues an earlier session.
func (l *lab) ask(dir, resume, prompt string, pictures ...[]byte) reply {
	l.t.Helper()
	var content []any
	for _, pic := range pictures {
		kind, media := "image", "image/png"
		if bytes.HasPrefix(pic, []byte("%PDF")) {
			kind, media = "document", "application/pdf" // attached the way the desktop app attaches a PDF
		}
		content = append(content, map[string]any{"type": kind, "source": map[string]any{
			"type": "base64", "media_type": media, "data": base64.StdEncoding.EncodeToString(pic),
		}})
	}
	content = append(content, map[string]any{"type": "text", "text": prompt})
	message, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})

	args := append([]string{"-p", "--model", "haiku", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}, l.args...)
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, l.claude, args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(append(message, '\n'))
	cmd.Env = append(append(cleanEnv(), "AM_HOME="+l.home), l.env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		l.t.Fatalf("Claude Code failed: %v\n%s\n%s", err, tail(errOut.String()), tail(out.String()))
	}

	r := reply{Raw: out.String()}
	scanner := bufio.NewScanner(&out)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var line struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			SessionID string `json:"session_id"`
			Result    string `json:"result"`
			IsError   bool   `json:"is_error"`
		}
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue
		}
		if line.SessionID != "" {
			r.Session = line.SessionID
		}
		if line.Type == "result" {
			r.Text = line.Result
			if line.IsError {
				l.t.Fatalf("Claude Code reported an error: %s", tail(r.Raw))
			}
		}
	}
	if r.Session == "" {
		l.t.Fatalf("no session id in the output:\n%s", tail(r.Raw))
	}
	return r
}

func tail(text string) string {
	if len(text) > 3000 {
		return "…" + text[len(text)-3000:]
	}
	return text
}

func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "CLAUDECODE=") || strings.HasPrefix(kv, "CLAUDE_CODE_ENTRYPOINT=") ||
			strings.HasPrefix(kv, "CLAUDE_CODE_SSE_PORT=") || strings.HasPrefix(kv, "AM_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func (l *lab) store() *store.Store {
	l.t.Helper()
	st, err := store.Open(filepath.Join(l.home, "notes.db"))
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { st.Close() })
	return st
}

func (l *lab) notes() []store.Item {
	l.t.Helper()
	items, err := l.store().List("", false, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	return items
}

func whole(it store.Item) string {
	return strings.Join([]string{it.Title, it.Showed, it.Details, it.Why, it.Outcome}, "\n")
}

func mustContain(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
			t.Errorf("%s does not mention %q:\n%s", what, want, text)
		}
	}
}

// run a program of ours directly, as a user would in a terminal.
func (l *lab) command(dir string, stdin string, args ...string) string {
	l.t.Helper()
	cmd := exec.Command(l.bin, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(cleanEnv(), "AM_HOME="+l.home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		l.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestProof(t *testing.T) {
	l := newLab(t)
	errorPicture := testkit.TextPNG(
		"Storage Service - Upload failed",
		"ERROR 4471: disk quota exceeded on vol-7",
		"Requested 62 GB, limit 40 GB",
		"2026-11-28 14:03 UTC, node stg-eu-2",
	)

	// 1. A session is shown a picture and works from it.
	first := l.ask(l.project, "",
		"This error stopped my upload. In one or two sentences say what it means. "+
			"Decision: we will raise the quota on vol-7 to 80 GB. Just acknowledge the decision; do not run any commands.",
		errorPicture)
	t.Logf("first session said: %s", first.Text)

	items := l.notes()
	if len(items) != 1 {
		t.Fatalf("%d attachments recorded after one picture, want 1", len(items))
	}
	note := items[0]
	if !note.HasNote() {
		t.Fatalf("CAPTURE FAILED: the picture was spotted but no note was written.\n%s", tail(first.Raw))
	}
	t.Logf("note written:\n%s", whole(note))
	mustContain(t, "the note", whole(note), "4471", "vol-7")
	mustContain(t, "the note's outcome", note.Outcome, "80")
	if note.Kind != "picture" || note.Bytes == 0 || note.Width == 0 {
		t.Errorf("attachment facts are incomplete: %+v", note)
	}

	t.Run("Recall: a brand-new session knows the picture without seeing it", func(t *testing.T) {
		second := l.ask(l.project, "",
			"In an earlier session I shared a screenshot of an error. I am not sending it again. "+
				"What was the error number, which volume was it on, and what did we decide? One sentence.")
		t.Logf("new session said: %s", second.Text)
		if second.Session == first.Session {
			t.Fatal("this was not a new session")
		}
		mustContain(t, "the new session's answer", second.Text, "4471", "vol-7", "80")
	})

	t.Run("Shortening: the list returns after the session is shortened", func(t *testing.T) {
		l.ask(l.project, first.Session, "/compact")
		given, _ := l.store().Events("index_given", 50)
		if !contains(given, "compact") {
			t.Errorf("no list was given after shortening; reasons seen: %v", given)
		}
		after := l.ask(l.project, first.Session,
			"What was the error number in the screenshot from the start of this session, and what did we decide? One sentence.")
		t.Logf("after shortening: %s", after.Text)
		mustContain(t, "the answer after shortening", after.Text, "4471", "80")
	})

	t.Run("Twice: the same picture again is one note", func(t *testing.T) {
		l.ask(l.project, "", "Same error again today. Acknowledge in five words; do not run any commands.", errorPicture)
		items := l.notes()
		var same []store.Item
		for _, it := range items {
			if it.Fingerprint == note.Fingerprint {
				same = append(same, it)
			}
		}
		if len(same) != 1 {
			t.Fatalf("%d notes for one picture", len(same))
		}
		if same[0].TimesSeen < 2 {
			t.Errorf("times seen = %d, want at least 2", same[0].TimesSeen)
		}
		if same[0].ID != note.ID {
			t.Error("the second paste did not reuse the first note")
		}
	})

	t.Run("Secret: a key in a picture never reaches the store", func(t *testing.T) {
		l.ask(l.project, "",
			"Which region is this service configured for? One short sentence.",
			testkit.TextPNG("Deploy settings", "API_KEY = "+secretKey, "REGION = eu-west-1", "REPLICAS = 3"))
		var found *store.Item
		for _, it := range l.notes() {
			it := it
			if strings.Contains(whole(it), secretKey) || strings.Contains(whole(it), secretKey[8:]) {
				t.Fatalf("THE KEY WAS STORED in %s:\n%s", it.Label(), whole(it))
			}
			if strings.Contains(strings.ToLower(whole(it)), "eu-west-1") {
				found = &it
			}
		}
		if found == nil {
			t.Error("no note was written for the settings picture")
		}
		data, _ := os.ReadFile(filepath.Join(l.home, "notes.db"))
		if bytes.Contains(data, []byte(secretKey)) || bytes.Contains(data, []byte(secretKey[8:])) {
			t.Error("the key is present somewhere in the store file")
		}
	})

	t.Run("Other folder: not listed there, found by search", func(t *testing.T) {
		other := filepath.Join(filepath.Dir(l.project), "elsewhere")
		l.makeProject(other)
		payload, _ := json.Marshal(map[string]any{
			"hook_event_name": "SessionStart", "source": "startup", "session_id": "other-session", "cwd": other,
		})
		if out := l.command(other, string(payload), "hook", "claude-code"); out != "" {
			t.Errorf("another project was shown this project's notes: %q", out)
		}
		if out := l.command(other, "", "search", "4471"); !strings.Contains(out, "Nothing found") {
			t.Errorf("project search in another folder found the note: %s", out)
		}
		if out := l.command(other, "", "search", "4471", "--all"); !strings.Contains(out, note.Label()) {
			t.Errorf("search of every project did not find the note: %s", out)
		}
	})

	stats, _ := l.store().Stats("")
	t.Logf("capture rate in this run: %.0f%% (%d of %d), typical paste-to-note %d s",
		stats.CaptureRate(), stats.Noted, stats.Spotted, stats.MedianSeconds)
	if stats.CaptureRate() < 100 {
		t.Errorf("capture rate %.0f%%, want 100%% in the proof", stats.CaptureRate())
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
