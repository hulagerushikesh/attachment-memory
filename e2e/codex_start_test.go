//go:build e2e

package e2e

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"attachment-memory/internal/config"
)

// TestCodexStart installs the plugin in a throwaway Codex and uses a note
// tool in a chat, without sending anything to a model. It needs no sign-in
// and spends no allowance. It proves that Codex can start the note tools and
// that they know which project the chat is in.
func TestCodexStart(t *testing.T) {
	codex := findCodex(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	codexHome := filepath.Join(home, ".codex")
	project := filepath.Join(root, "project")
	os.MkdirAll(codexHome, 0o700)
	os.MkdirAll(filepath.Join(project, ".git"), 0o700)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	kept := filepath.Join(home, ".attachment-memory", "bin", "attachment-memory-"+config.Version+ext)
	if out, err := exec.Command("go", "build", "-o", kept, "../cmd/attachment-memory").CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, out)
	}
	env := append(cleanEnv(), "HOME="+home, "CODEX_HOME="+codexHome)
	repo, _ := filepath.Abs("..")
	for _, args := range [][]string{
		{"plugin", "marketplace", "add", repo},
		{"plugin", "add", "attachment-memory@attachment-memory"},
	} {
		cmd := exec.Command(codex, args...)
		cmd.Dir, cmd.Env = root, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("codex %v: %v\n%s", args, err, out)
		}
	}

	server := exec.Command(codex, "app-server")
	server.Dir, server.Env = root, env
	in, _ := server.StdinPipe()
	out, _ := server.StdoutPipe()
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(90*time.Second, func() { server.Process.Kill() })
	defer func() { timer.Stop(); server.Process.Kill(); server.Wait() }()
	lines := bufio.NewReaderSize(out, 1<<20)
	ask := func(id int, method string, params map[string]any) map[string]any {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		io.WriteString(in, string(data)+"\n")
		for {
			line, err := lines.ReadBytes('\n')
			if err != nil {
				t.Fatalf("%s: no answer from Codex: %v", method, err)
			}
			var m map[string]any
			if json.Unmarshal(line, &m) == nil && m["id"] == float64(id) && m["method"] == nil {
				if m["error"] != nil {
					t.Fatalf("%s: %v", method, m["error"])
				}
				result, _ := m["result"].(map[string]any)
				return result
			}
		}
	}
	ask(1, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "attachment-memory-test", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true},
	})
	io.WriteString(in, `{"method":"initialized"}`+"\n")
	thread, _ := ask(2, "thread/start", map[string]any{"cwd": project})["thread"].(map[string]any)
	id, _ := thread["id"].(string)
	if id == "" {
		t.Fatal("Codex did not start a chat")
	}

	// What the plugin's own step does when a chat starts in Codex.
	hook := exec.Command(kept, "hook", "claude-code", "--plugin")
	hook.Env = append(env, "PLUGIN_ROOT="+root)
	payload, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "source": "startup", "session_id": id, "cwd": project})
	hook.Stdin = strings.NewReader(string(payload))
	if out, err := hook.CombinedOutput(); err != nil {
		t.Fatalf("the start step: %v\n%s", err, out)
	}

	if log, err := os.ReadFile(filepath.Join(home, ".attachment-memory", "errors.log")); err == nil {
		t.Logf("errors.log: %s", log)
	}
	use := func(n int, tool string, arguments map[string]any) string {
		data, _ := json.Marshal(ask(n, "mcpServer/tool/call", map[string]any{
			"threadId": id, "server": "attachment_memory", "tool": tool, "arguments": arguments}))
		return string(data)
	}
	saved := use(3, "note_save", map[string]any{"url": "https://example.com/plan", "title": "The plan"})
	mustContain(t, "saving", saved, "saved")
	listed := use(4, "note_list", map[string]any{})
	mustContain(t, "the list for the chat's project", listed, "The plan", "project")
	t.Log(listed)
}
