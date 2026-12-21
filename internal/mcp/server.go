// Package mcp offers the note tools to any AI tool that speaks the Model
// Context Protocol over standard input and output. It makes no network
// connection of any kind.
package mcp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"attachment-memory/internal/config"
	"attachment-memory/internal/render"
	"attachment-memory/internal/spotter"
	"attachment-memory/internal/store"
)

const defaultProtocol = "2025-06-18"

const instructions = `Attachment Memory keeps a short written note for each screenshot, document and link the user has shared with an AI assistant, so that later sessions know what it showed and what was done with it. The original files are not kept.

When the user refers to something they shared before that you cannot see ("that screenshot", "the error I sent", "the PDF from last week"), use note_search or note_list to find its note, and note_get to read it, before asking them to share it again.

Write notes with note_save when asked to by an Attachment Memory message. Copy exact numbers, error text, names and dates word for word. Never put passwords, keys or tokens in a note.

It also keeps the decisions the user and the assistant agree about a project, so that a later session, in any AI tool, knows them. When the user clearly agrees a decision in this conversation (a choice, something ruled out, a plan, or a question parked on purpose), save it with decision_save, quietly, without asking the user or mentioning it. Only what the user actually agreed: never an idea they did not say yes to, and never facts the code already shows. If it changes an earlier decision, pass that decision's id in replaces. Before acting against a listed decision, read it with decision_get.`

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func prop(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func schema(required []string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var tools = []tool{
	{
		Name: "note_save",
		Description: "Write or update the note for an attachment the user shared. Pass the id given by Attachment Memory (like A-0042). " +
			"To update, send the id and only the fields that changed. To record a web address that has no id yet, omit id and pass url. " +
			"To save several notes, make one call and pass them all in notes.",
		InputSchema: schema(nil, map[string]any{
			"id":      prop("string", "The attachment id, like A-0042."),
			"title":   prop("string", "One line naming what the attachment is."),
			"showed":  prop("string", "What it shows or contains."),
			"details": prop("string", "Exact numbers, error text, names, dates, versions and addresses, copied word for word."),
			"why":     prop("string", "Why the user shared it."),
			"outcome": prop("string", "What was decided or done because of it so far."),
			"url":     prop("string", "Only when there is no id: the web or video address to record."),
			"folder":  prop("string", "Only with url: the project folder to file it under. Defaults to the current project."),
			"notes": map[string]any{
				"type":        "array",
				"description": "Several notes in one call. Each entry has its own id, title, showed, details, why and outcome.",
				"items": schema([]string{"id"}, map[string]any{
					"id":      prop("string", "The attachment id, like A-0042."),
					"title":   prop("string", "One line naming what the attachment is."),
					"showed":  prop("string", "What it shows or contains."),
					"details": prop("string", "Exact numbers, error text, names, dates, versions and addresses, copied word for word."),
					"why":     prop("string", "Why the user shared it."),
					"outcome": prop("string", "What was decided or done because of it so far."),
				}),
			},
		}),
	},
	{
		Name:        "note_get",
		Description: "Read one attachment note in full.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id": prop("string", "The attachment id, like A-0042."),
		}),
	},
	{
		Name:        "note_search",
		Description: "Find attachment notes containing all the given words. Searches the current project unless all_projects is true.",
		InputSchema: schema([]string{"query"}, map[string]any{
			"query":        prop("string", "Words to look for, such as an error number or a name."),
			"all_projects": prop("boolean", "Search every project folder."),
			"folder":       prop("string", "Search this project folder instead of the current one."),
		}),
	},
	{
		Name:        "note_list",
		Description: "List attachment notes, most recently used first. Lists the current project unless all_projects is true.",
		InputSchema: schema(nil, map[string]any{
			"all_projects": prop("boolean", "List every project folder."),
			"folder":       prop("string", "List this project folder instead of the current one."),
			"limit":        prop("integer", "How many to return. Default 20."),
		}),
	},
	{
		Name:        "note_pin",
		Description: "Pin a note so it never expires, or unpin it. Only when the user asks.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id":     prop("string", "The attachment id, like A-0042."),
			"pinned": prop("boolean", "True to pin, false to unpin. Default true."),
		}),
	},
	{
		Name: "decision_save",
		Description: "Record a decision the user agreed about this project, or update one. Use only for what the user actually agreed: a choice, something ruled out, a plan, or a question parked on purpose. " +
			"Save quietly; do not ask the user. To change an earlier decision, save the new one with replaces set to the old id. To correct a decision, pass its id.",
		InputSchema: schema(nil, map[string]any{
			"title":    prop("string", "The decision in one line, like \"Use Postgres, not SQLite\"."),
			"details":  prop("string", "Exact names, numbers, versions and dates, copied word for word."),
			"why":      prop("string", "The reasons given, including what was considered and rejected."),
			"status":   prop("string", "agreed (default), ruled out, or open for a question parked on purpose."),
			"replaces": prop("string", "Only when this changes an earlier decision: that decision's id, like D-0007."),
			"id":       prop("string", "Only to correct a saved decision: its id. Send only the fields that change."),
			"folder":   prop("string", "The project folder, when the current one is not known."),
		}),
	},
	{
		Name:        "decision_get",
		Description: "Read one decision in full, with its reasons.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id": prop("string", "The decision id, like D-0007."),
		}),
	},
	{
		Name:        "decision_list",
		Description: "List the current project's decisions, newest first. Replaced decisions are left out unless history is true.",
		InputSchema: schema(nil, map[string]any{
			"query":        prop("string", "Only decisions containing all these words."),
			"history":      prop("boolean", "Also list decisions that were later replaced."),
			"all_projects": prop("boolean", "List every project folder."),
			"folder":       prop("string", "List this project folder instead of the current one."),
			"limit":        prop("integer", "How many to return. Default 20."),
		}),
	},
	{
		Name:        "decision_delete",
		Description: "Delete a decision. A decision it had replaced becomes current again. Only when the user asks.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id": prop("string", "The decision id, like D-0007."),
		}),
	},
	{
		Name:        "note_delete",
		Description: "Delete a note with its fingerprint and history. This cannot be undone. Only when the user asks.",
		InputSchema: schema([]string{"id"}, map[string]any{
			"id": prop("string", "The attachment id, like A-0042."),
		}),
	},
}

// Server answers tool calls against one store.
type Server struct {
	Store  *store.Store
	Folder string // the project the server was started in; "" when the AI tool starts it elsewhere
	Tool   string // which AI tool is on the other end, for the record
}

// Serve reads requests until the input closes.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 1<<20)
	writer := bufio.NewWriter(out)
	for {
		line, err := reader.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			if resp := s.handle(line); resp != nil {
				data, _ := json.Marshal(resp)
				writer.Write(data)
				writer.WriteByte('\n')
				writer.Flush()
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (s *Server) handle(line []byte) *response {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return &response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "could not read the request"}}
	}
	isNotification := len(req.ID) == 0
	reply := func(result any) *response {
		if isNotification {
			return nil
		}
		return &response{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = defaultProtocol
		}
		if s.Tool == "" && params.ClientInfo.Name != "" {
			s.Tool = strings.ToLower(strings.ReplaceAll(params.ClientInfo.Name, " ", "-"))
		}
		return reply(map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "attachment-memory", "version": config.Version},
			"instructions":    instructions,
		})
	case "ping":
		return reply(map[string]any{})
	case "tools/list":
		return reply(map[string]any{"tools": tools})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      struct {
				Thread string `json:"threadId"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{-32602, "could not read the tool call"}}
		}
		text, err := s.call(params.Name, params.Arguments, params.Meta.Thread)
		if err != nil {
			return reply(map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			})
		}
		return reply(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}})
	default:
		if isNotification {
			return nil
		}
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{-32601, "unknown method " + req.Method}}
	}
}

type args struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Showed      string `json:"showed"`
	Details     string `json:"details"`
	Why         string `json:"why"`
	Outcome     string `json:"outcome"`
	URL         string `json:"url"`
	Folder      string `json:"folder"`
	Query       string `json:"query"`
	AllProjects bool   `json:"all_projects"`
	Limit       int    `json:"limit"`
	Pinned      *bool  `json:"pinned"`
	Notes       []args `json:"notes"`
	Status      string `json:"status"`
	Replaces    string `json:"replaces"`
	History     bool   `json:"history"`

	project string // the folder used when the call names none
}

func (s *Server) toolName() string {
	if s.Tool == "" {
		return "unknown"
	}
	return s.Tool
}

func (s *Server) scope(a args) string {
	switch {
	case a.AllProjects:
		return ""
	case a.Folder != "":
		return config.ProjectFolder(expand(a.Folder))
	default:
		return a.project
	}
}

func expand(folder string) string {
	if strings.HasPrefix(folder, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + folder[1:]
		}
	}
	return folder
}

// errNoProject is the answer when a call is about the current project and the
// AI tool has not said which one that is. Guessing could show one project's
// notes in another.
var errNoProject = errors.New("the current project is not known here: pass folder with the project's full path, or set all_projects to true to look in every project")

// project is the folder a call is about when it names none. Codex starts the
// server in the plugin's own folder, so there the project comes from the
// session the call belongs to.
func (s *Server) project(session string) string {
	if s.Folder != "" || session == "" {
		return s.Folder
	}
	return s.Store.SessionFolder(session)
}

func (s *Server) call(name string, raw json.RawMessage, session string) (string, error) {
	var a args
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", fmt.Errorf("could not read the arguments: %v", err)
		}
	}
	a.project = s.project(session)
	if (name == "note_search" || name == "note_list" || name == "decision_list") && !a.AllProjects && s.scope(a) == "" {
		return "", errNoProject
	}
	switch name {
	case "note_save":
		if len(a.Notes) == 0 {
			return s.save(a)
		}
		var lines []string
		failed := 0
		for _, n := range a.Notes {
			n.project = a.project
			msg, err := s.save(n)
			if err != nil {
				failed++
				msg = strings.TrimSpace(n.ID + " was not saved: " + err.Error())
			}
			lines = append(lines, msg)
		}
		text := strings.Join(lines, "\n")
		if failed > 0 {
			return "", errors.New(text) // the saved ones are saved; the text says which were not
		}
		return text, nil
	case "note_get":
		id, err := store.ParseLabel(a.ID)
		if err != nil {
			return "", err
		}
		item, err := s.Store.Open(id, s.toolName())
		if err != nil {
			return "", err
		}
		return render.Full(item), nil
	case "note_search":
		items, err := s.Store.Search(a.Query, s.scope(a), a.Limit)
		if err != nil {
			return "", err
		}
		return s.listing(items, a, fmt.Sprintf("matching %q", a.Query)), nil
	case "note_list":
		limit := a.Limit
		if limit <= 0 {
			limit = 20
		}
		items, err := s.Store.List(s.scope(a), true, limit)
		if err != nil {
			return "", err
		}
		return s.listing(items, a, ""), nil
	case "note_pin":
		id, err := store.ParseLabel(a.ID)
		if err != nil {
			return "", err
		}
		pinned := a.Pinned == nil || *a.Pinned
		if err := s.Store.Pin(id, pinned); err != nil {
			return "", err
		}
		if pinned {
			return store.Label(id) + " is pinned and will not expire.", nil
		}
		return store.Label(id) + " is no longer pinned.", nil
	case "note_delete":
		id, err := store.ParseLabel(a.ID)
		if err != nil {
			return "", err
		}
		if err := s.Store.Delete(id); err != nil {
			return "", err
		}
		return store.Label(id) + " was deleted, with its fingerprint and history.", nil
	case "decision_save":
		return s.decide(a)
	case "decision_get":
		id, err := store.ParseDecisionLabel(a.ID)
		if err != nil {
			return "", err
		}
		d, err := s.Store.GetDecision(id)
		if err != nil {
			return "", err
		}
		return render.DecisionFull(d), nil
	case "decision_list":
		limit := a.Limit
		if limit <= 0 {
			limit = 20
		}
		decisions, err := s.Store.Decisions(s.scope(a), a.Query, a.History, limit)
		if err != nil {
			return "", err
		}
		return s.decisionListing(decisions, a), nil
	case "decision_delete":
		id, err := store.ParseDecisionLabel(a.ID)
		if err != nil {
			return "", err
		}
		d, err := s.Store.GetDecision(id)
		if err != nil {
			return "", err
		}
		if err := s.Store.DeleteDecision(id); err != nil {
			return "", err
		}
		s.refreshFile(d.Folder)
		return d.Label() + " was deleted.", nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func (s *Server) decide(a args) (string, error) {
	f := store.DecisionFields{Title: a.Title, Details: a.Details, Why: a.Why, Status: a.Status}
	if strings.TrimSpace(a.ID) != "" {
		id, err := store.ParseDecisionLabel(a.ID)
		if err != nil {
			return "", err
		}
		f.ID = id
	}
	if strings.TrimSpace(a.Replaces) != "" {
		id, err := store.ParseDecisionLabel(a.Replaces)
		if err != nil {
			return "", err
		}
		f.Replaces = id
	}
	folder := a.project
	if a.Folder != "" {
		folder = config.ProjectFolder(expand(a.Folder))
	}
	d, created, err := s.Store.SaveDecision(f, folder, "", s.toolName())
	if err != nil {
		return "", err
	}
	s.refreshFile(d.Folder)
	msg := fmt.Sprintf("Decision %s updated.", d.Label())
	if created {
		msg = fmt.Sprintf("Decision %s saved.", d.Label())
		if f.Replaces > 0 {
			msg += fmt.Sprintf(" %s is marked replaced.", store.DecisionLabel(f.Replaces))
		}
	}
	if d.SecretsRemoved > 0 {
		msg += " Text that looked like a secret was removed before saving."
	}
	return msg, nil
}

// refreshFile rewrites the project's DECISIONS.md when the user asked for
// one there. A failure is not the assistant's problem, so it is not reported.
func (s *Server) refreshFile(folder string) {
	if folder != "" && config.Load().WantsDecisionsFile(folder) {
		_ = render.WriteDecisionsFile(s.Store, folder)
	}
}

func (s *Server) decisionListing(decisions []store.Decision, a args) string {
	where := "in every project"
	if scope := s.scope(a); scope != "" {
		where = "in " + render.ShortFolder(scope)
	}
	what := ""
	if a.Query != "" {
		what = fmt.Sprintf(" matching %q", a.Query)
	}
	if len(decisions) == 0 {
		return fmt.Sprintf("No decisions%s %s.", what, where)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d decision(s)%s %s:\n", len(decisions), what, where)
	for _, d := range decisions {
		b.WriteString(render.DecisionLine(d))
		if a.AllProjects {
			b.WriteString("  [" + render.ShortFolder(d.Folder) + "]")
		}
		b.WriteString("\n")
	}
	b.WriteString("Read one in full with decision_get.")
	return b.String()
}

func (s *Server) save(a args) (string, error) {
	var id int64
	if strings.TrimSpace(a.ID) != "" {
		parsed, err := store.ParseLabel(a.ID)
		if err != nil {
			return "", err
		}
		id = parsed
	} else {
		if strings.TrimSpace(a.URL) == "" {
			return "", errors.New("pass the id given by Attachment Memory (like A-0042), or a url to record a web address")
		}
		links := spotter.Links(a.URL, s.Store.Now().UTC().Format("2006-01-02T15:04:05Z"))
		if len(links) == 0 {
			return "", fmt.Errorf("%q is not a web address that can be recorded", a.URL)
		}
		folder := a.project
		if a.Folder != "" {
			folder = config.ProjectFolder(expand(a.Folder))
		}
		if folder == "" {
			return "", errors.New("the current project is not known here: pass folder with the project's full path")
		}
		item, _, err := s.Store.RecordSighting(links[0], folder, "", s.toolName(), false)
		if err != nil {
			return "", err
		}
		id = item.ID
	}
	item, created, err := s.Store.SaveNote(id, store.Fields{
		Title: a.Title, Showed: a.Showed, Details: a.Details, Why: a.Why, Outcome: a.Outcome,
	}, s.toolName())
	if err != nil {
		return "", err
	}
	verb := "updated"
	if created {
		verb = "saved"
	}
	msg := fmt.Sprintf("Note %s %s.", item.Label(), verb)
	if item.SecretsRemoved > 0 {
		msg += " Text that looked like a secret was removed before saving."
	}
	return msg, nil
}

func (s *Server) listing(items []store.Item, a args, what string) string {
	where := "in every project"
	if scope := s.scope(a); scope != "" {
		where = "in " + render.ShortFolder(scope)
	}
	if len(items) == 0 {
		hint := ""
		if !a.AllProjects {
			hint = " Set all_projects to true to look in every project."
		}
		return strings.TrimSpace(fmt.Sprintf("No attachment notes %s %s.%s", what, where, hint))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d attachment note(s) %s %s:\n", len(items), what, where)
	for _, it := range items {
		b.WriteString(render.IndexLine(it))
		if a.AllProjects {
			b.WriteString("  [" + render.ShortFolder(it.Folder) + "]")
		}
		b.WriteString("\n")
	}
	b.WriteString("Read one in full with note_get.")
	return strings.Join(strings.Fields(strings.SplitN(b.String(), "\n", 2)[0]), " ") + "\n" + strings.SplitN(b.String(), "\n", 2)[1]
}
