package main

import (
	"encoding/json"
	"os"
	"reflect"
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

	// Codex reads its own copy of the plugin's details, which must not drift.
	var claude, codex map[string]any
	data, _ = os.ReadFile("../../plugin/.claude-plugin/plugin.json")
	_ = json.Unmarshal(data, &claude)
	data, _ = os.ReadFile("../../plugin/.codex-plugin/plugin.json")
	if err := json.Unmarshal(data, &codex); err != nil {
		t.Fatal(err)
	}
	if codex["mcpServers"] != "./.codex-plugin/mcp.json" {
		t.Errorf("Codex is sent to %v for the note tools", codex["mcpServers"])
	}
	delete(codex, "mcpServers")
	// The Codex app's own presentation block (icon, category) exists only there.
	if ui, ok := codex["interface"].(map[string]any); !ok || ui["composerIcon"] != "./assets/icon.png" {
		t.Errorf("Codex has no icon in its plugin details: %v", codex["interface"])
	} else if info, err := os.Stat("../../plugin/assets/icon.png"); err != nil || info.Size() > 50<<10 {
		t.Error("the Codex icon is missing or larger than 50 KB")
	}
	delete(codex, "interface")
	if !reflect.DeepEqual(claude, codex) {
		t.Error("the Claude Code and Codex plugin details differ")
	}

	for file, command := range map[string]string{
		"../../plugin/.mcp.json":              "${CLAUDE_PLUGIN_ROOT}/scripts/attachment-memory",
		"../../plugin/.codex-plugin/mcp.json": "./scripts/attachment-memory",
	} {
		var servers struct {
			MCPServers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		data, _ = os.ReadFile(file)
		if err := json.Unmarshal(data, &servers); err != nil {
			t.Fatal(err)
		}
		if len(servers.MCPServers) != 1 {
			t.Errorf("%s names %d servers, want 1", file, len(servers.MCPServers))
		}
		for name, server := range servers.MCPServers {
			want := "mcp__plugin_" + manifest.Name + "_" + name + "__note_save"
			if want != hook.PluginSaveTool {
				t.Errorf("the assistant would be told to call %s, but the plugin provides %s", hook.PluginSaveTool, want)
			}
			// The plugin's own program, named directly: no shell script.
			if server.Command != command || !reflect.DeepEqual(server.Args, []string{"mcp"}) {
				t.Errorf("%s starts %q %q", file, server.Command, server.Args)
			}
		}
	}

	hooks, _ := os.ReadFile("../../plugin/hooks/hooks.json")
	if !regexp.MustCompile(`"matcher": "mcp__plugin_attachment-memory_notes__note_\.\*\|mcp__notes__note_\.\*"`).Match(hooks) {
		t.Error("the plugin's tool-approval step does not match its own note tools")
	}
}
