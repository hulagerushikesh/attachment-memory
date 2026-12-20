//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"attachment-memory/internal/config"
	"attachment-memory/internal/store"
	"attachment-memory/internal/testkit"
)

// TestInstalled checks the real install on this machine: the user's own
// Claude Code settings, the registered note tools and the real store. It
// works in a throwaway project folder and deletes the note it creates.
//
// Run:  AM_CHECK_INSTALL=1 go test -tags e2e ./e2e/ -run TestInstalled -v
func TestInstalled(t *testing.T) {
	if os.Getenv("AM_CHECK_INSTALL") == "" {
		t.Skip("set AM_CHECK_INSTALL=1 to check the real install")
	}
	claude := findClaude(t)
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(project, ".git"), 0o700)

	st, err := store.Open(config.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	defer st.DeleteFolder(project) // leave the real store as we found it

	picture := testkit.TextPNG("Install check", "ERROR 7302: license server unreachable", "host lic-03, port 27000")
	content := []any{
		map[string]any{"type": "image", "source": map[string]any{
			"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(picture),
		}},
		map[string]any{"type": "text", "text": "What does this error say? One short sentence. Do not run any commands."},
	}
	message, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "-p", "--model", "haiku",
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	cmd.Dir = project
	cmd.Stdin = bytes.NewReader(append(message, '\n'))
	cmd.Env = cleanEnv()
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("Claude Code failed: %v\n%s\n%s", err, tail(errOut.String()), tail(out.String()))
	}

	items, err := st.List(project, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("the installed program spotted %d attachments, want 1. Run: attachment-memory doctor\n%s", len(items), tail(out.String()))
	}
	if !items[0].HasNote() {
		t.Fatalf("spotted but no note was written. Are the note tools registered?\n%s", tail(out.String()))
	}
	note := whole(items[0])
	t.Logf("note written by the installed program:\n%s", note)
	for _, want := range []string{"7302", "lic-03"} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q", want)
		}
	}
}
