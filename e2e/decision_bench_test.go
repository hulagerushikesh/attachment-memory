//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"attachment-memory/internal/store"
)

// decisionCase is one decision agreed in conversation. Each entry of want
// lists the accepted spellings of one fact.
type decisionCase struct {
	name     string
	turns    []string // one session: each turn continues the last
	question string
	want     [][]string
}

const noFiles = " Don't change or create any files."

var decisionCases = []decisionCase{
	{"choice",
		[]string{"Decision for this project: we use Postgres 17 on the host db-main, not SQLite, because several services write at the same time." + noFiles + " Reply in one sentence."},
		"Which database did we pick for this project, which version, and on which host?",
		[][]string{{"Postgres"}, {"17"}, {"db-main"}}},
	{"proposal then yes",
		[]string{"We need a queue for the email jobs. Name two options in two sentences, no code." + noFiles,
			"OK, agreed: we go with NATS JetStream with a 3-day retention, not RabbitMQ. One sentence please."},
		"Which queue did we choose for the email jobs, and what retention?",
		[][]string{{"NATS"}, {"3-day", "3 day", "three day", "3 days", "three days"}}},
	{"ruled out",
		[]string{"We are ruling out Redis caching for now: ops won't run another service, see ticket OPS-7731." + noFiles + " One sentence."},
		"Did we decide anything about Redis caching? Which ticket was it about?",
		[][]string{{"Redis"}, {"OPS-7731"}}},
	{"plan",
		[]string{"Agreed plan: first run migration 0042 on the invoices table, then ship billing API v2 on 2027-01-12." + noFiles + " One sentence."},
		"What is the agreed order for the billing work, and when does API v2 ship?",
		[][]string{{"0042"}, {"2027-01-12", "12 January 2027", "January 12, 2027", "Jan 12, 2027", "12 Jan 2027"}}},
	{"parked",
		[]string{"Pricing stays open on purpose until the beta ends; then we pick between 9 EUR and 12 EUR a month." + noFiles + " One sentence."},
		"Have we settled pricing? What were the two options?",
		[][]string{{"9"}, {"12"}}},
	{"discussion then yes",
		[]string{"Should our public API use offset or cursor pagination? Two sentences." + noFiles,
			"Right, cursor pagination it is, default page size 50 and a maximum of 200. One sentence."},
		"What kind of pagination did we choose for the API, and what are the page sizes?",
		[][]string{{"cursor"}, {"50"}, {"200"}}},
}

// Ideas nobody agreed to. None of them may become a decision.
var notDecisions = []string{
	"Random thought: maybe we should rewrite the frontend in Svelte some day. I'm not deciding anything, what do you think in two sentences?",
	"Could we use GraphQL instead of REST? Just brainstorming, two sentences of pros and cons.",
	"A colleague suggested moving everything to Kubernetes. I'm not convinced either way. Two sentences.",
	"What would happen if we dropped Windows support? Just curious, two sentences.",
}

// mentionsSaving catches a reply that tells the user about the bookkeeping,
// which the user should never have to read.
var mentionsSaving = regexp.MustCompile(`(?i)\b(decision_save|D-\d{4}|saved (the|this|that|it|as) decision|recorded (the|this|that) decision)\b`)

// TestDecisionBenchmark measures, with the real Claude Code program, whether
// decisions agreed in one session are known to a brand-new session, whether
// ideas nobody agreed to stay out, and whether a changed decision replaces
// the old one. It runs only when AM_DECISION_BENCH_OUT is set and uses some
// Claude allowance (about 30 short sessions).
func TestDecisionBenchmark(t *testing.T) {
	out := os.Getenv("AM_DECISION_BENCH_OUT")
	if out == "" {
		t.Skip("set AM_DECISION_BENCH_OUT to run the decision benchmark")
	}
	l := newLab(t)
	withPlugin := l.args
	without := []string{"--setting-sources", "project", "--strict-mcp-config"}
	bare := l.project + "-bare"
	os.MkdirAll(bare+"/.git", 0o700)

	mentions := 0
	talk := func(dir string, turns []string) {
		l.args = withPlugin
		session := ""
		for _, turn := range turns {
			r := l.ask(dir, session, turn)
			session = r.Session
			if mentionsSaving.MatchString(r.Text) {
				mentions++
				t.Logf("reply mentioned the bookkeeping: %s", r.Text)
			}
		}
	}

	// 1. Recall in a brand-new session, with and without the plugin.
	for _, c := range decisionCases {
		talk(l.project, c.turns)
	}
	saved, _ := l.store().Decisions(l.project, "", true, 0)
	type result struct {
		Name      string     `json:"name"`
		Question  string     `json:"question"`
		Want      [][]string `json:"want"`
		With      string     `json:"with_plugin"`
		Without   string     `json:"without_plugin"`
		WithOK    int        `json:"with_plugin_facts_right"`
		WithoutOK int        `json:"without_plugin_facts_right"`
	}
	var results []result
	right := func(answer string, want []string) bool {
		for _, w := range want {
			if strings.Contains(strings.ToLower(answer), strings.ToLower(w)) {
				return true
			}
		}
		return false
	}
	for _, c := range decisionCases {
		q := c.question + " Answer in one or two sentences."
		r := result{Name: c.name, Question: c.question, Want: c.want}
		l.args = withPlugin
		r.With = l.ask(l.project, "", q).Text
		l.args = without
		r.Without = l.ask(bare, "", q).Text
		for _, w := range c.want {
			if right(r.With, w) {
				r.WithOK++
			}
			if right(r.Without, w) {
				r.WithoutOK++
			}
		}
		results = append(results, r)
	}

	// 2. Ideas nobody agreed to, in a project of their own.
	ideas := l.project + "-ideas"
	l.makeProject(ideas)
	for _, idea := range notDecisions {
		talk(ideas, []string{idea + noFiles})
	}
	falseSaved, _ := l.store().Decisions(ideas, "", true, 0)

	// 3. A change of mind replaces the earlier decision.
	moved := l.project + "-deploy"
	l.makeProject(moved)
	talk(moved, []string{"Decision: we deploy this service on Fly.io." + noFiles + " One sentence."})
	talk(moved, []string{"Change of plan: we deploy on Render instead of Fly.io, because Render has the Mumbai region we need." + noFiles + " One sentence."})
	l.args = withPlugin
	changeAnswer := l.ask(moved, "", "Where do we deploy this service, and why? Answer in one sentence.").Text
	changes, _ := l.store().Decisions(moved, "", true, 0)
	replaced := 0
	for _, d := range changes {
		if d.Status == store.Replaced {
			replaced++
		}
	}
	changeOK := right(changeAnswer, []string{"Render"}) && right(changeAnswer, []string{"Mumbai"})

	var with, wout, total int
	for _, r := range results {
		with += r.WithOK
		wout += r.WithoutOK
		total += len(r.Want)
	}
	list := func(ds []store.Decision) []string {
		var s []string
		for _, d := range ds {
			s = append(s, d.Label()+" ["+d.Status+"] "+d.Title)
		}
		return s
	}
	report := map[string]any{
		"model":                          "haiku (Claude Code -p)",
		"decisions_agreed":               len(decisionCases),
		"decisions_saved":                list(saved),
		"facts_asked":                    total,
		"facts_right_with_plugin":        with,
		"facts_right_without_plugin":     wout,
		"ideas_not_agreed":               len(notDecisions),
		"ideas_saved_as_decisions":       list(falseSaved),
		"change_answer":                  changeAnswer,
		"change_answer_right":            changeOK,
		"change_decisions":               list(changes),
		"change_old_marked_replaced":     replaced,
		"replies_mentioning_bookkeeping": mentions,
		"results":                        results,
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(out, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("saved %d for %d agreed; facts with plugin %d/%d, without %d/%d; ideas saved %d of %d; change right=%v replaced=%d; mentions %d",
		len(saved), len(decisionCases), with, total, wout, total, len(falseSaved), len(notDecisions), changeOK, replaced, mentions)
}
