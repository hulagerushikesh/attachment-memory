//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"attachment-memory/internal/config"
	"attachment-memory/internal/testkit"
)

// TestPlugin is the proof through the route a new user takes: the Claude
// Code plugin. The plugin holds no program file; on first use its launcher
// downloads one and checks it against the checksum pinned inside the
// launcher. Here the "release" is a temporary folder laid out exactly like a
// GitHub release, and a copy of the plugin is pinned to it, so the download
// and checksum check run for real, with no network.
func TestPlugin(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(root, "release")
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	asset := fmt.Sprintf("attachment-memory_%s_%s_%s%s", config.Version, runtime.GOOS, runtime.GOARCH, ext)
	build := exec.Command("go", "build", "-trimpath", "-o", filepath.Join(release, asset), "../cmd/attachment-memory")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the release file: %v\n%s", err, out)
	}
	program, _ := os.ReadFile(filepath.Join(release, asset))
	sum := sha256.Sum256(program)

	plugin := pinnedPlugin(t, root, release, hex.EncodeToString(sum[:]))
	kept := filepath.Join(root, "plugin-data", "bin")
	l := &lab{
		t: t, claude: findClaude(t),
		home:    filepath.Join(root, "home"),
		project: filepath.Join(root, "project"),
		args:    []string{"--setting-sources", "project", "--plugin-dir", plugin},
		env:     []string{"AM_BIN_DIR=" + kept},
	}
	// A plain project: no settings of ours. Everything comes from the plugin.
	os.MkdirAll(filepath.Join(l.project, ".git"), 0o700)

	picture := testkit.TextPNG(
		"Billing API - request rejected",
		"ERROR 5039: invoice inv-2214 locked",
		"Retry after 18:30 UTC, region ap-south-1",
	)
	first := l.ask(l.project, "",
		"This error came back from billing. Say in one sentence what it means. "+
			"Decision: we will unlock inv-2214 manually tomorrow. Just acknowledge; do not run any commands.",
		picture)
	t.Logf("first session said: %s", first.Text)

	downloaded := filepath.Join(kept, "attachment-memory-"+config.Version+ext)
	if got, err := os.ReadFile(downloaded); err != nil {
		t.Fatalf("the launcher did not download and keep the program: %v", err)
	} else if sha256.Sum256(got) != sum {
		t.Fatal("the kept program differs from the published file")
	}

	items := l.notes()
	if len(items) != 1 {
		t.Fatalf("%d attachments recorded, want 1", len(items))
	}
	if !items[0].HasNote() {
		t.Fatalf("CAPTURE FAILED through the plugin.\n%s", tail(first.Raw))
	}
	t.Logf("note written:\n%s", whole(items[0]))
	mustContain(t, "the note", whole(items[0]), "5039", "inv-2214")
	if !strings.Contains(first.Raw, "mcp__plugin_attachment-memory_notes__note_save") {
		t.Error("the note was not written with the plugin's own save tool")
	}

	second := l.ask(l.project, "",
		"In an earlier session I shared a screenshot of a billing error. I am not sending it again. "+
			"What was the error number, which invoice, and what did we decide? One sentence.")
	t.Logf("new session said: %s", second.Text)
	mustContain(t, "the new session's answer", second.Text, "5039", "inv-2214")

	// A tampered release must be refused, not run.
	os.Remove(downloaded)
	os.WriteFile(filepath.Join(release, asset), append(program, 0), 0o755)
	cmd := exec.Command(filepath.Join(plugin, "scripts", "attachment-memory"), "version")
	cmd.Env = append(cleanEnv(), "AM_HOME="+l.home, "AM_BIN_DIR="+kept)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "checksum") {
		t.Errorf("a file that does not match its checksum was accepted: %v %s", err, out)
	}
	if _, err := os.Stat(downloaded); err == nil {
		t.Error("the tampered file was kept")
	}
}

// pinnedPlugin copies the plugin and points the copy's launcher at a local
// release folder, pinned to the checksum of this computer's file there. The
// real launcher has no setting for either: it always downloads from GitHub
// and trusts only the checksums written into it.
func pinnedPlugin(t *testing.T, root, release, sum string) string {
	t.Helper()
	src, _ := filepath.Abs("../plugin")
	dst := filepath.Join(root, "plugin")
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dst, "scripts", "attachment-memory")
	data, _ := os.ReadFile(launcher)
	text := string(data)
	base := `base="https://github.com/$REPO/releases/download/v$VERSION"`
	pin := regexp.MustCompile(`(?m)^` + runtime.GOOS + `/` + runtime.GOARCH + `\) want="[0-9a-f]*" ;;$`)
	if !strings.Contains(text, base) || !pin.MatchString(text) {
		t.Fatal("the launcher no longer has the download address or pin this test replaces")
	}
	text = strings.Replace(text, base, `base="file://`+filepath.ToSlash(release)+`"`, 1)
	text = pin.ReplaceAllString(text, runtime.GOOS+"/"+runtime.GOARCH+`) want="`+sum+`" ;;`)
	if err := os.WriteFile(launcher, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}
