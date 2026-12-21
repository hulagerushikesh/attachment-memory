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
)

// TestDecisionsAcrossTools proves that a decision agreed in Claude Code is
// known to a new Codex chat in the same project, and the reverse. Both tools
// share one notes file. It spends Codex allowance, so it runs only with
// AM_PROOF_CODEX=1.
func TestDecisionsAcrossTools(t *testing.T) {
	if os.Getenv("AM_PROOF_CODEX") != "1" {
		t.Skip("uses the Codex allowance of whoever is signed in; set AM_PROOF_CODEX=1 to run")
	}
	codex := findCodex(t)
	realAuth := filepath.Join(os.Getenv("HOME"), ".codex", "auth.json")
	if _, err := os.Stat(realAuth); err != nil {
		t.Skip("Codex is not signed in on this machine")
	}
	l := newLab(t)

	// Codex keeps notes in HOME/.attachment-memory: point that at the lab's store.
	home := filepath.Join(filepath.Dir(l.home), "codex-user")
	codexHome := filepath.Join(home, ".codex")
	os.MkdirAll(codexHome, 0o700)
	if err := os.Symlink(l.home, filepath.Join(home, ".attachment-memory")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realAuth, filepath.Join(codexHome, "auth.json")); err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	kept := filepath.Join(l.home, "bin", "attachment-memory-"+config.Version+ext)
	if out, err := exec.Command("go", "build", "-o", kept, "../cmd/attachment-memory").CombinedOutput(); err != nil {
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
	run(filepath.Dir(l.home), "plugin", "marketplace", "add", repo)
	run(filepath.Dir(l.home), "plugin", "add", "attachment-memory@attachment-memory")
	ask := []string{"exec", "--skip-git-repo-check", "--dangerously-bypass-hook-trust", "--trust"}

	// Claude Code decides; Codex is asked.
	l.ask(l.project, "", "Decision for this project: we use Postgres 17 on the host db-main, not SQLite, because several services write at the same time."+noFiles+" One sentence.")
	if got, _ := l.store().Decisions(l.project, "", false, 0); len(got) != 1 {
		t.Fatalf("%d decisions recorded in Claude Code, want 1", len(got))
	}
	answer := run(l.project, append(ask, "Which database did we pick for this project, which version, and on which host? One sentence.")...)
	t.Logf("Codex said:\n%s", tail(answer))
	mustContain(t, "Codex's answer", lastAnswer(answer), "Postgres", "17", "db-main")

	// Codex decides; Claude Code is asked.
	run(l.project, append(ask, "Right, agreed: the public API uses cursor pagination, default page size 50 and a maximum of 200."+noFiles+" One sentence.")...)
	got, _ := l.store().Decisions(l.project, "", false, 0)
	if len(got) != 2 {
		for _, d := range got {
			t.Logf("decision: %s %s", d.Label(), d.Title)
		}
		t.Fatalf("%d decisions after Codex, want 2", len(got))
	}
	reply := l.ask(l.project, "", "What pagination did we choose for the API, and what page sizes? One sentence.")
	t.Logf("Claude Code said: %s", reply.Text)
	mustContain(t, "Claude Code's answer", reply.Text, "cursor", "50", "200")
}

// lastAnswer is Codex's final message: the text after its last "codex" line.
func lastAnswer(out string) string {
	if i := strings.LastIndex(out, "\ncodex\n"); i >= 0 {
		return out[i:]
	}
	return out
}
