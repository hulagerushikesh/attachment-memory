package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"attachment-memory/internal/config"
	"attachment-memory/internal/hook"
	"attachment-memory/internal/ojson"
	"attachment-memory/internal/store"
)

const (
	hookArgs  = "hook claude-code"
	allowRule = "mcp__attachment-memory__*"
	mcpName   = "attachment-memory"
)

// The moments at which Claude Code runs us. PreToolUse is limited to our
// own note tools, so that saving a note never asks the user for permission.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "Stop", "PreCompact", "PreToolUse"}

func claudeDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func settingsPath() string { return filepath.Join(claudeDir(), "settings.json") }

func selfPath() (string, error) {
	if path := os.Getenv("AM_SELF_PATH"); path != "" {
		return path, nil // lets tests stand in for an installed copy
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func isOurs(command string) bool {
	return strings.Contains(command, "attachment-memory") && strings.Contains(command, hookArgs)
}

// isOurEntry recognises our step in both shapes setup writes: one command
// line, or (on Windows) a program path with its arguments listed apart.
func isOurEntry(entry *ojson.Value) bool {
	command := entry.Get("command").Str()
	if isOurs(command) {
		return true
	}
	args := entry.Get("args")
	if args == nil || !args.IsArray {
		return false
	}
	var parts []string
	for _, a := range args.Items {
		parts = append(parts, a.Str())
	}
	return strings.Contains(command, "attachment-memory") && strings.Join(parts, " ") == hookArgs
}

// pluginEnabled says whether the Attachment Memory plugin is switched on in
// Claude Code, in which case the plugin, not setup, connects us.
func pluginEnabled() bool {
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		return false
	}
	doc, err := ojson.Parse(data)
	if err != nil {
		return false
	}
	plugins := doc.Get("enabledPlugins")
	if plugins == nil || !plugins.IsObject {
		return false
	}
	for _, m := range plugins.Members {
		if on, _ := m.Val.Scalar.(bool); on && strings.HasPrefix(m.Key, "attachment-memory@") {
			return true
		}
	}
	return false
}

// findClaude locates the Claude Code program, which we ask to register the
// note tools so that we never edit its internal files ourselves.
func findClaude() string {
	if path := os.Getenv("AM_CLAUDE_BIN"); path != "" {
		return path
	}
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	exe := "claude"
	if runtime.GOOS == "windows" {
		exe = "claude.exe"
	}
	patterns := []string{
		filepath.Join(home, ".vscode", "extensions", "anthropic.claude-code-*", "resources", "native-binary", exe),
		filepath.Join(home, ".local", "bin", exe),
	}
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		sort.Strings(matches)
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	return ""
}

func onlyTool(args []string, verb string) error {
	if len(args) < 1 || args[0] != "claude-code" {
		return fmt.Errorf("usage: attachment-memory %s claude-code   (other tools come in later releases)", verb)
	}
	return nil
}

func setup(args []string, out io.Writer) error {
	if err := onlyTool(args, "setup"); err != nil {
		return err
	}
	bin, err := selfPath()
	if err != nil {
		return err
	}
	if strings.Contains(bin, os.TempDir()) || strings.Contains(bin, "go-build") {
		return fmt.Errorf("this copy of the program is in a temporary folder (%s). Install it somewhere permanent first", bin)
	}
	st, err := store.Open(config.StorePath())
	if err != nil {
		return fmt.Errorf("the store could not be created: %w", err)
	}
	st.Close()

	path := settingsPath()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	doc, err := ojson.Parse(data)
	if err != nil {
		return fmt.Errorf("%s is not valid JSON, so it was left untouched: %w", path, err)
	}
	if !doc.IsObject {
		return fmt.Errorf("%s does not hold a settings object, so it was left untouched", path)
	}

	if pluginEnabled() {
		fmt.Fprintln(out, "The Attachment Memory plugin is already installed in Claude Code, so nothing else is needed.")
		return nil
	}

	removeOurs(doc) // so running setup twice never duplicates anything
	hooks := doc.Ensure("hooks", false)
	for _, event := range hookEvents {
		entry := ojson.Object()
		entry.Set("type", ojson.String("command"))
		if runtime.GOOS == "windows" {
			// Windows may run hook lines through PowerShell, which does not
			// treat a quoted path as a program. Listing the arguments apart
			// makes Claude Code start the program directly, with no shell.
			entry.Set("command", ojson.String(bin))
			args := ojson.Array()
			for _, a := range strings.Fields(hookArgs) {
				args.Items = append(args.Items, ojson.String(a))
			}
			entry.Set("args", args)
		} else {
			entry.Set("command", ojson.String(fmt.Sprintf("%q %s", bin, hookArgs)))
		}
		entry.Set("timeout", ojson.Number(15))
		list := ojson.Array()
		list.Items = append(list.Items, entry)
		group := ojson.Object()
		if event == "PreToolUse" {
			group.Set("matcher", ojson.String(hook.ToolMatcher))
		}
		group.Set("hooks", list)
		groups := hooks.Ensure(event, true)
		groups.Items = append(groups.Items, group)
	}

	if len(data) > 0 {
		backup := path + ".before-attachment-memory-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(backup, data, 0o600); err != nil {
			return fmt.Errorf("could not back up your settings, so nothing was changed: %w", err)
		}
		fmt.Fprintf(out, "Backed up your settings to %s\n", backup)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(path, ojson.Marshal(doc)); err != nil {
		return err
	}
	fmt.Fprintf(out, "Added %d automatic steps to %s\n", len(hookEvents), path)

	if claude := findClaude(); claude != "" {
		_ = exec.Command(claude, "mcp", "remove", "--scope", "user", mcpName).Run()
		cmd := exec.Command(claude, "mcp", "add", "--scope", "user", mcpName, "--", bin, "mcp")
		cmd.Env = cleanEnv()
		if output, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(out, "Could not register the note tools automatically (%v: %s).\nRun this yourself:\n  claude mcp add --scope user %s -- %q mcp\n",
				err, strings.TrimSpace(string(output)), mcpName, bin)
		} else {
			fmt.Fprintln(out, "Registered the note tools with Claude Code")
		}
	} else {
		fmt.Fprintf(out, "Claude Code's own command was not found, so register the note tools yourself:\n  claude mcp add --scope user %s -- %q mcp\n", mcpName, bin)
	}
	fmt.Fprintln(out, "Done. New sessions pick this up straight away. To undo: attachment-memory remove claude-code")
	return nil
}

func remove(args []string, out io.Writer) error {
	if err := onlyTool(args, "remove"); err != nil {
		return err
	}
	path := settingsPath()
	data, err := os.ReadFile(path)
	if err == nil {
		doc, err := ojson.Parse(data)
		if err != nil {
			return fmt.Errorf("%s is not valid JSON, so it was left untouched: %w", path, err)
		}
		if removeOurs(doc) {
			if err := writeFileAtomic(path, ojson.Marshal(doc)); err != nil {
				return err
			}
			fmt.Fprintf(out, "Removed the automatic steps from %s\n", path)
		} else {
			fmt.Fprintf(out, "Nothing of ours was found in %s\n", path)
		}
	}
	if claude := findClaude(); claude != "" {
		cmd := exec.Command(claude, "mcp", "remove", "--scope", "user", mcpName)
		cmd.Env = cleanEnv()
		if cmd.Run() == nil {
			fmt.Fprintln(out, "Unregistered the note tools from Claude Code")
		}
	} else {
		fmt.Fprintf(out, "To unregister the note tools, run: claude mcp remove --scope user %s\n", mcpName)
	}
	fmt.Fprintln(out, "Your notes are kept. To delete them too: attachment-memory delete --everything")
	return nil
}

// removeOurs takes our entries out of a settings document, leaving every
// other entry and the order of keys as they were.
func removeOurs(doc *ojson.Value) bool {
	changed := false
	if hooks := doc.Get("hooks"); hooks != nil && hooks.IsObject {
		for _, event := range append([]string{}, memberKeys(hooks)...) {
			groups := hooks.Get(event)
			if groups == nil || !groups.IsArray {
				continue
			}
			var keptGroups []*ojson.Value
			for _, group := range groups.Items {
				list := group.Get("hooks")
				if list == nil || !list.IsArray {
					keptGroups = append(keptGroups, group)
					continue
				}
				var kept []*ojson.Value
				for _, entry := range list.Items {
					if isOurEntry(entry) {
						changed = true
						continue
					}
					kept = append(kept, entry)
				}
				if len(kept) == 0 && len(list.Items) > 0 {
					continue // the group held only our entry
				}
				list.Items = kept
				keptGroups = append(keptGroups, group)
			}
			groups.Items = keptGroups
			if len(keptGroups) == 0 {
				hooks.Delete(event)
			}
		}
		if len(hooks.Members) == 0 {
			doc.Delete("hooks")
		}
	}
	if perms := doc.Get("permissions"); perms != nil && perms.IsObject {
		if allow := perms.Get("allow"); allow != nil && allow.IsArray {
			var kept []*ojson.Value
			for _, rule := range allow.Items {
				if rule.Str() == allowRule {
					changed = true
					continue
				}
				kept = append(kept, rule)
			}
			if len(kept) != len(allow.Items) {
				allow.Items = kept
				if len(kept) == 0 {
					perms.Delete("allow")
				}
				if len(perms.Members) == 0 {
					doc.Delete("permissions")
				}
			}
		}
	}
	return changed
}

func memberKeys(v *ojson.Value) []string {
	keys := make([]string, 0, len(v.Members))
	for _, m := range v.Members {
		keys = append(keys, m.Key)
	}
	return keys
}

func writeFileAtomic(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := path + ".attachment-memory-tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cleanEnv lets us call Claude Code's command from inside a Claude Code session.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "CLAUDECODE=") || strings.HasPrefix(kv, "CLAUDE_CODE_ENTRYPOINT=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// doctor checks, in plain words, that everything is connected.
func doctor(out io.Writer, st *store.Store) error {
	problems := 0
	ok := func(format string, a ...any) { fmt.Fprintf(out, "OK       "+format+"\n", a...) }
	bad := func(format string, a ...any) {
		problems++
		fmt.Fprintf(out, "PROBLEM  "+format+"\n", a...)
	}

	ok("The store opens: %s", config.StorePath())
	if _, err := st.Search("check", "", 1); err != nil {
		bad("Search is not working: %v", err)
	} else {
		ok("Search works")
	}

	cfg := config.Load()
	if cfg.Paused {
		bad("Capture is paused. Run: attachment-memory resume")
	}

	bin, _ := selfPath()
	data, err := os.ReadFile(settingsPath())
	if pluginEnabled() {
		ok("Connected to Claude Code through the Attachment Memory plugin")
	} else if err != nil {
		bad("Claude Code settings not found at %s. Run: attachment-memory setup claude-code", settingsPath())
	} else if doc, err := ojson.Parse(data); err != nil {
		bad("Claude Code settings are not valid JSON: %v", err)
	} else {
		for _, event := range hookEvents {
			found, stale := false, ""
			if groups := doc.Get("hooks").Get(event); groups != nil {
				for _, group := range groups.Items {
					if list := group.Get("hooks"); list != nil {
						for _, entry := range list.Items {
							command := entry.Get("command").Str()
							if isOurEntry(entry) {
								found = true
								if !strings.Contains(command, bin) {
									stale = command
								}
							}
						}
					}
				}
			}
			switch {
			case !found:
				bad("Claude Code is not set to run us at %s. Run: attachment-memory setup claude-code", event)
			case stale != "":
				bad("Claude Code runs a different copy of the program at %s. Run: attachment-memory setup claude-code", event)
			default:
				ok("Claude Code runs us at %s", event)
			}
		}
	}

	if last := lastEvent(st); last == "" {
		fmt.Fprintln(out, "NOTE     No session has been seen yet. Start a new Claude Code session, then run this again")
	} else {
		ok("Last session seen: %s", last)
	}

	if info, err := os.Stat(filepath.Join(config.Home(), "errors.log")); err == nil && info.Size() > 0 {
		if time.Since(info.ModTime()) < 7*24*time.Hour {
			bad("Faults were logged in the last week. See %s", filepath.Join(config.Home(), "errors.log"))
		}
	} else {
		ok("No faults logged")
	}

	stats, _ := st.Stats("")
	if rate := stats.CaptureRate(); rate >= 0 {
		fmt.Fprintf(out, "NOTE     Capture rate so far: %.0f%% (%d of %d)\n", rate, stats.Noted, stats.Spotted)
	}
	if problems > 0 {
		return fmt.Errorf("%d problem(s) found", problems)
	}
	fmt.Fprintln(out, "Everything is connected.")
	return nil
}

func lastEvent(st *store.Store) string {
	stamp := st.Meta("last_event")
	if stamp == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, stamp); err == nil {
		return t.Local().Format("2 Jan 2006 15:04")
	}
	return stamp
}
