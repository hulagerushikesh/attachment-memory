package mcp

import (
	"attachment-memory/internal/config"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"attachment-memory/internal/store"
)

type client struct {
	t      *testing.T
	server *Server
	nextID int
}

func newClient(t *testing.T) *client {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &client{t: t, server: &Server{Store: st, Folder: "/p/a", Tool: "test"}}
}

// send runs requests through the server exactly as an AI tool would.
func (c *client) send(lines ...string) []map[string]any {
	c.t.Helper()
	var out bytes.Buffer
	if err := c.server.Serve(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		c.t.Fatal(err)
	}
	var responses []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			c.t.Fatalf("response is not one JSON object per line: %q", line)
		}
		responses = append(responses, resp)
	}
	return responses
}

// call uses one tool and returns its text and whether it reported an error.
func (c *client) call(tool string, arguments map[string]any) (string, bool) {
	c.t.Helper()
	c.nextID++
	params, _ := json.Marshal(map[string]any{"name": tool, "arguments": arguments})
	resp := c.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, c.nextID, params))
	if len(resp) != 1 {
		c.t.Fatalf("%d responses to one call", len(resp))
	}
	result, _ := resp[0]["result"].(map[string]any)
	if result == nil {
		c.t.Fatalf("no result: %v", resp[0])
	}
	content := result["content"].([]any)[0].(map[string]any)
	isError, _ := result["isError"].(bool)
	return content["text"].(string), isError
}

func (c *client) spot(fp, folder string) store.Item {
	c.t.Helper()
	c.server.Store.GetSession("s1", "test")
	item, _, err := c.server.Store.RecordSighting(store.Spotted{
		Kind: "picture", MediaType: "image/png", Fingerprint: fp, Bytes: 2048, Width: 800, Height: 600,
		MessageTime: "2026-11-28T10:00:00Z", Position: 1,
	}, folder, "s1", "test", false)
	if err != nil {
		c.t.Fatal(err)
	}
	return item
}

func TestHandshakeAndToolList(t *testing.T) {
	c := newClient(t)
	resp := c.send(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"Claude Code","version":"2"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
	)
	if len(resp) != 4 {
		t.Fatalf("%d responses, want 4 (a notification gets none)", len(resp))
	}
	init := resp[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" {
		t.Errorf("did not agree to the client's protocol version: %v", init["protocolVersion"])
	}
	if !strings.Contains(init["instructions"].(string), "note_search") {
		t.Error("no instructions for the assistant")
	}
	listed := resp[1]["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, entry := range listed {
		tool := entry.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["inputSchema"].(map[string]any)["type"] != "object" {
			t.Errorf("%v has no object schema", tool["name"])
		}
	}
	for _, want := range []string{"note_save", "note_get", "note_search", "note_list", "note_pin", "note_delete",
		"decision_save", "decision_get", "decision_list", "decision_delete"} {
		if !names[want] {
			t.Errorf("tool %s is missing", want)
		}
	}
	if resp[3]["error"] == nil {
		t.Error("an unknown method should be refused, not ignored")
	}
}

func TestSaveReadSearchThroughTheTools(t *testing.T) {
	c := newClient(t)
	item := c.spot("fp1", "/p/a")
	other := c.spot("fp2", "/p/b")

	text, isErr := c.call("note_save", map[string]any{
		"id": item.Label(), "title": "Disk quota error", "showed": "A red dialog",
		"details": "ERROR 4471: disk quota exceeded on vol-7. token: sk-live-abcdefghijklmnop123456",
		"why":     "To find the cause", "outcome": "Investigating",
	})
	if isErr || !strings.Contains(text, "saved") || !strings.Contains(text, "secret") {
		t.Fatalf("save: %q (error=%v)", text, isErr)
	}
	c.call("note_save", map[string]any{"id": other.Label(), "title": "Other project", "details": "ERROR 4471 too"})

	text, _ = c.call("note_save", map[string]any{"id": item.Label(), "outcome": "Quota raised to 50 GB"})
	if !strings.Contains(text, "updated") {
		t.Errorf("update: %q", text)
	}

	full, _ := c.call("note_get", map[string]any{"id": item.Label()})
	for _, want := range []string{"ERROR 4471", "vol-7", "Quota raised to 50 GB", "A red dialog", "800x600", "[secret removed]"} {
		if !strings.Contains(full, want) {
			t.Errorf("full note lacks %q:\n%s", want, full)
		}
	}
	if strings.Contains(full, "abcdefghijklmnop") {
		t.Errorf("secret came back out:\n%s", full)
	}

	here, _ := c.call("note_search", map[string]any{"query": "4471"})
	if !strings.Contains(here, item.Label()) || strings.Contains(here, other.Label()) {
		t.Errorf("project search should find only this project's note:\n%s", here)
	}
	everywhere, _ := c.call("note_search", map[string]any{"query": "4471", "all_projects": true})
	if !strings.Contains(everywhere, item.Label()) || !strings.Contains(everywhere, other.Label()) {
		t.Errorf("search of every project should find both:\n%s", everywhere)
	}
	nothing, _ := c.call("note_search", map[string]any{"query": "zebra"})
	if !strings.Contains(nothing, "No attachment notes") || !strings.Contains(nothing, "all_projects") {
		t.Errorf("empty search should say so and suggest searching wider: %q", nothing)
	}
	listed, _ := c.call("note_list", map[string]any{})
	if !strings.Contains(listed, "Disk quota error") || strings.Contains(listed, "Other project") {
		t.Errorf("list: %s", listed)
	}
}

func TestPinDeleteAndMistakes(t *testing.T) {
	c := newClient(t)
	item := c.spot("fp1", "/p/a")
	c.call("note_save", map[string]any{"id": item.Label(), "title": "T", "details": "D"})

	if text, isErr := c.call("note_pin", map[string]any{"id": item.Label()}); isErr || !strings.Contains(text, "pinned") {
		t.Errorf("pin: %q", text)
	}
	if got, _ := c.server.Store.Get(item.ID); !got.Pinned {
		t.Error("not pinned")
	}
	if text, isErr := c.call("note_delete", map[string]any{"id": item.Label()}); isErr || !strings.Contains(text, "deleted") {
		t.Errorf("delete: %q", text)
	}
	for name, arguments := range map[string]map[string]any{
		"note_get":    {"id": item.Label()},
		"note_save":   {"title": "no id and no url"},
		"note_pin":    {"id": "nonsense"},
		"no_such_one": {},
	} {
		if text, isErr := c.call(name, arguments); !isErr {
			t.Errorf("%s should report an error, got %q", name, text)
		}
	}
}

func TestRecordingALinkWithoutAnId(t *testing.T) {
	c := newClient(t)
	text, isErr := c.call("note_save", map[string]any{
		"url": "https://example.com/guide", "title": "Setup guide", "showed": "Install steps",
		"details": "Needs Go 1.24 or later", "outcome": "Used steps 1 to 3",
	})
	if isErr || !strings.Contains(text, "saved") {
		t.Fatalf("save by url: %q", text)
	}
	listed, _ := c.call("note_list", map[string]any{})
	if !strings.Contains(listed, "Setup guide") || !strings.Contains(listed, "link") {
		t.Errorf("link note not listed: %s", listed)
	}
}

func TestSeveralNotesInOneCall(t *testing.T) {
	c := newClient(t)
	one, two := c.spot("fp1", "/p/a"), c.spot("fp2", "/p/a")
	text, failed := c.call("note_save", map[string]any{"notes": []map[string]any{
		{"id": one.Label(), "title": "First", "outcome": "a"}, {"id": two.Label(), "title": "Second", "outcome": "b"},
	}})
	if failed || !strings.Contains(text, one.Label()+" saved") || !strings.Contains(text, two.Label()+" saved") {
		t.Fatalf("both notes should be saved: %q", text)
	}
	text, failed = c.call("note_save", map[string]any{"notes": []map[string]any{
		{"id": one.Label(), "outcome": "changed"}, {"id": "A-9999", "title": "None"},
	}})
	if got, _ := c.server.Store.Get(one.ID); !failed || got.Outcome != "changed" || !strings.Contains(text, "A-9999 was not saved") {
		t.Errorf("the good entry should be kept and the bad one named: %q", text)
	}
}

// Codex starts the server in the plugin's own folder, so the project has to
// come from the chat a call belongs to, and is never guessed.
func TestProjectComesFromTheChat(t *testing.T) {
	c := newClient(t)
	mine, other := c.spot("fp1", "/p/a"), c.spot("fp2", "/p/b")
	c.call("note_save", map[string]any{"id": mine.Label(), "title": "Mine"})
	c.call("note_save", map[string]any{"id": other.Label(), "title": "Other"})
	st := c.server.Store
	if _, _, err := st.GetSession("chat-a", "codex"); err != nil {
		t.Fatal(err)
	}
	st.SetIndexFolder("chat-a", "/p/a")
	c.server.Folder = ""

	ask := func(thread, tool, arguments string) string {
		resp := c.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"_meta":{"threadId":%q},"name":%q,"arguments":%s}}`, thread, tool, arguments))
		data, _ := json.Marshal(resp[0])
		return string(data)
	}
	for _, tool := range []string{"note_list", "note_search"} {
		arguments := `{}`
		if tool == "note_search" {
			arguments = `{"query":"Mine"}`
		}
		if got := ask("chat-a", tool, arguments); !strings.Contains(got, "Mine") || strings.Contains(got, "Other") {
			t.Errorf("%s in a known chat: %s", tool, got)
		}
		if got := ask("chat-x", tool, arguments); !strings.Contains(got, "isError") || strings.Contains(got, "Mine") {
			t.Errorf("%s in an unknown chat should ask for the project: %s", tool, got)
		}
	}
	if got := ask("chat-x", "note_list", `{"all_projects":true}`); !strings.Contains(got, "Mine") || !strings.Contains(got, "Other") {
		t.Errorf("all projects: %s", got)
	}
	if got := ask("chat-x", "note_save", `{"url":"https://example.com/a","title":"A page"}`); !strings.Contains(got, "isError") {
		t.Errorf("a link with no known project was filed: %s", got)
	}
	if got := ask("chat-a", "note_save", `{"notes":[{"url":"https://example.com/b","title":"B page"}]}`); strings.Contains(got, "isError") {
		t.Errorf("a link in a known chat: %s", got)
	}
	if items, _ := st.List("/p/a", true, 0); len(items) != 2 {
		t.Errorf("%d notes in the chat's project, want 2", len(items))
	}
}

func TestDecisionsThroughTheTools(t *testing.T) {
	c := newClient(t)
	text, failed := c.call("decision_save", map[string]any{
		"title": "Use Postgres, not SQLite", "details": "Postgres 17 on db-main", "why": "several writers",
	})
	if failed || !strings.Contains(text, "D-0001 saved") {
		t.Fatalf("save: %s", text)
	}
	c.call("decision_save", map[string]any{"title": "No Redis", "status": "ruled out"})
	text, failed = c.call("decision_save", map[string]any{"title": "Use SQLite after all", "replaces": "D-0001"})
	if failed || !strings.Contains(text, "D-0001 is marked replaced") {
		t.Fatalf("replace: %s", text)
	}
	text, _ = c.call("decision_list", map[string]any{})
	if strings.Contains(text, "D-0001") || !strings.Contains(text, "D-0002") || !strings.Contains(text, "D-0003") {
		t.Errorf("current list: %s", text)
	}
	text, _ = c.call("decision_list", map[string]any{"history": true})
	if !strings.Contains(text, "replaced by D-0003") {
		t.Errorf("history: %s", text)
	}
	text, _ = c.call("decision_get", map[string]any{"id": "D-0001"})
	if !strings.Contains(text, "Postgres 17 on db-main") || !strings.Contains(text, "several writers") {
		t.Errorf("get: %s", text)
	}
	if text, failed = c.call("decision_save", map[string]any{"title": "x", "status": "maybe"}); !failed {
		t.Errorf("an unknown status was accepted: %s", text)
	}
	if text, failed = c.call("decision_get", map[string]any{"id": "A-0001"}); !failed {
		t.Errorf("an attachment id was read as a decision: %s", text)
	}
	if text, failed = c.call("decision_delete", map[string]any{"id": "D-0003"}); failed || !strings.Contains(text, "deleted") {
		t.Errorf("delete: %s", text)
	}
	text, _ = c.call("decision_list", map[string]any{})
	if !strings.Contains(text, "D-0001") {
		t.Errorf("deleting the newer decision should bring the older one back: %s", text)
	}
}

func TestDecisionsFileOnlyWhereAskedFor(t *testing.T) {
	t.Setenv("AM_HOME", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	on, off := t.TempDir(), t.TempDir()
	cfg := config.Default()
	cfg.SetDecisionsFile(on, true)
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{on, off} {
		c := &client{t: t, server: &Server{Store: st, Folder: folder, Tool: "test"}}
		if text, failed := c.call("decision_save", map[string]any{"title": "Ship on Friday", "why": "after the migration"}); failed {
			t.Fatal(text)
		}
	}
	data, err := os.ReadFile(filepath.Join(on, "DECISIONS.md"))
	if err != nil || !strings.Contains(string(data), "Ship on Friday") || !strings.Contains(string(data), "after the migration") {
		t.Errorf("DECISIONS.md where it was asked for: %v\n%s", err, data)
	}
	if _, err := os.Stat(filepath.Join(off, "DECISIONS.md")); err == nil {
		t.Error("DECISIONS.md was written in a folder that did not ask for it")
	}
}
