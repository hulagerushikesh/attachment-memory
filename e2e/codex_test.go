//go:build e2e

package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"attachment-memory/internal/config"
	"attachment-memory/internal/store"
	"attachment-memory/internal/testkit"
)

func findCodex(t *testing.T) string {
	if path := os.Getenv("AM_CODEX_BIN"); path != "" {
		return path
	}
	if path, err := exec.LookPath("codex"); err == nil {
		return path
	}
	for _, path := range []string{"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex", "/Applications/Codex.app/Contents/Resources/codex"} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	t.Skip("Codex was not found on this machine")
	return ""
}

// TestCodex is the proof for Codex, through the same plugin a user installs
// from the listing. Codex runs in a throwaway home folder, signed in with the
// machine's existing Codex sign-in, so the user's own Codex is untouched.
// It spends the signed-in person's Codex allowance, so it runs only when
// asked for with AM_PROOF_CODEX=1.
func TestCodex(t *testing.T) {
	if os.Getenv("AM_PROOF_CODEX") != "1" {
		t.Skip("uses the Codex allowance of whoever is signed in; set AM_PROOF_CODEX=1 to run")
	}
	codex := findCodex(t)
	realAuth := filepath.Join(os.Getenv("HOME"), ".codex", "auth.json")
	if _, err := os.Stat(realAuth); err != nil {
		t.Skip("Codex is not signed in on this machine")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	codexHome := filepath.Join(home, ".codex")
	os.MkdirAll(codexHome, 0o700)
	if err := os.Symlink(realAuth, filepath.Join(codexHome, "auth.json")); err != nil {
		t.Fatal(err)
	}

	// Codex starts the note tools with a bare environment, so the program
	// must already be where the plugin keeps it: this stands in for the
	// first-run download, which TestPlugin proves on its own.
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	kept := filepath.Join(home, ".attachment-memory", "bin", "attachment-memory-"+config.Version+ext)
	build := exec.Command("go", "build", "-o", kept, "../cmd/attachment-memory")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, out)
	}

	env := append(cleanEnv(), "HOME="+home, "CODEX_HOME="+codexHome)
	run := func(dir string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, codex, args...)
		cmd.Dir, cmd.Env = dir, env
		cmd.Stdin = strings.NewReader("")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("codex %v: %v\n%s", args[:1], err, tail(string(out)))
		}
		return string(out)
	}
	repo, _ := filepath.Abs("..")
	run(root, "plugin", "marketplace", "add", repo)
	run(root, "plugin", "add", "attachment-memory@attachment-memory")

	project := filepath.Join(root, "project")
	os.MkdirAll(filepath.Join(project, ".git"), 0o700)
	picture := filepath.Join(root, "error.png")
	os.WriteFile(picture, testkit.TextPNG(
		"Checkout service - payment declined",
		"ERROR 6120: card network timeout, gateway gw-3",
		"Order ord-88412, 2026-11-28 15:10 UTC",
	), 0o600)

	ask := []string{"exec", "--skip-git-repo-check", "--dangerously-bypass-hook-trust", "--trust"}
	first := run(project, append(ask,
		"This error came from checkout. Say in one sentence what it means. "+
			"Decision: we switch order ord-88412 to gateway gw-1 and retry. Just acknowledge; do not run any commands.",
		"-i", picture)...) // the image option takes every argument after it, so it goes last
	t.Logf("first session:\n%s", tail(first))

	st, err := store.Open(filepath.Join(home, ".attachment-memory", "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items, _ := st.List("", false, 0)
	if len(items) != 1 {
		t.Fatalf("%d attachments recorded in Codex, want 1", len(items))
	}
	if !items[0].HasNote() {
		records, _ := filepath.Glob(filepath.Join(codexHome, "sessions", "*", "*", "*", "*.jsonl"))
		for _, r := range records {
			data, _ := os.ReadFile(r)
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, "note_") || strings.Contains(line, "Attachment Memory") || strings.Contains(line, "mcp") {
					if len(line) > 1500 {
						line = line[:1500]
					}
					t.Log(line)
				}
			}
		}
		log, _ := os.ReadFile(filepath.Join(home, ".attachment-memory", "errors.log"))
		t.Logf("errors.log: %s", log)
		t.Fatalf("CAPTURE FAILED in Codex: the picture was spotted but no note was written")
	}
	t.Logf("note written:\n%s", whole(items[0]))
	// In Codex the note is often drafted from the conversation, so it holds
	// what the user said and what the assistant answered. Text that is only
	// in the picture (here the error number) is kept only if the assistant
	// mentioned it, which is reported but not required.
	mustContain(t, "the note", whole(items[0]), "gw-3", "ord-88412", "gw-1")
	if !strings.Contains(whole(items[0]), "6120") {
		t.Log("known limit: the error number was only in the picture and the assistant did not mention it")
	}

	second := run(project, append(ask,
		"In an earlier session I shared a screenshot of a checkout error. I am not sending it again. "+
			"What was the error number, which order, and what did we decide? One sentence. Do not run any commands.")...)
	t.Logf("new session:\n%s", tail(second))
	answer := second
	if i := strings.LastIndex(second, "\ncodex\n"); i >= 0 {
		answer = second[i:]
	}
	mustContain(t, "the new Codex session's answer", answer, "ord-88412", "gw-1")

	// Links count too, which is how a shared video is remembered.
	run(project, append(ask, "Keep this video for later: https://www.youtube.com/watch?v=AVy0hy4qSnQ . "+
		"Do not open it. Decision: watch the ledger chapter first. Acknowledge in five words; do not run any commands.")...)
	var video *store.Item
	items, _ = st.List("", false, 0)
	for _, it := range items {
		it := it
		if it.Kind == "video" {
			video = &it
		}
	}
	if video == nil || !video.HasNote() {
		t.Fatal("the shared video link was not noted in Codex")
	}
	t.Logf("video note:\n%s", whole(*video))
	recall := run(project, append(ask, "Earlier I shared a YouTube video. What was its link and what did I decide to do first? One sentence. Do not run any commands.")...)
	if i := strings.LastIndex(recall, "\ncodex\n"); i >= 0 {
		recall = recall[i:]
	}
	mustContain(t, "the answer about the video", recall, "AVy0hy4qSnQ", "ledger")
}
