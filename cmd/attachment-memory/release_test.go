package main

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
	"testing"

	"attachment-memory/internal/config"
	"attachment-memory/internal/hook"
)

// The version and names must agree everywhere a user's install reads them:
// the program, the plugin listing, and the launcher that downloads the
// program. A mismatch would download the wrong file or none at all.
func TestReleaseFilesAgree(t *testing.T) {
	var manifest struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	data, err := os.ReadFile("../../plugin/.claude-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != config.Version {
		t.Errorf("plugin says %s, program says %s", manifest.Version, config.Version)
	}

	for file, pattern := range map[string]string{
		"../../plugin/scripts/attachment-memory": `(?m)^VERSION="([^"]+)"`,
		"../../install.sh":                       `(?m)^VERSION="([^"]+)"`,
		"../../install.ps1":                      `(?m)^\$Version = '([^']+)'`,
	} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(pattern).FindSubmatch(data)
		if m == nil || string(m[1]) != config.Version {
			t.Errorf("%s downloads version %q, program is %s", file, m, config.Version)
		}
	}
	if info, err := os.Stat("../../plugin/scripts/attachment-memory"); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm()&0o111 == 0) {
		t.Error("the launcher is not marked as runnable")
	}

	var servers struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	data, _ = os.ReadFile("../../plugin/.mcp.json")
	if err := json.Unmarshal(data, &servers); err != nil {
		t.Fatal(err)
	}
	for name := range servers.MCPServers {
		want := "mcp__plugin_" + manifest.Name + "_" + name + "__note_save"
		if want != hook.PluginSaveTool {
			t.Errorf("the assistant would be told to call %s, but the plugin provides %s", hook.PluginSaveTool, want)
		}
	}

	hooks, _ := os.ReadFile("../../plugin/hooks/hooks.json")
	if !regexp.MustCompile(`"matcher": "mcp__plugin_attachment-memory_notes__note_\.\*\|mcp__notes__note_\.\*"`).Match(hooks) {
		t.Error("the plugin's tool-approval step does not match its own note tools")
	}
}
