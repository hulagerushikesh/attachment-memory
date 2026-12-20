//go:build e2e

package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"attachment-memory/internal/testkit"
)

// benchCase is one made-up screenshot. The message that comes with it states
// only a decision; the question later asks for details that appear only in
// the picture, so a correct answer must come from the note.
type benchCase struct {
	lines    []string
	message  string
	question string
	want     []string
}

var benchCases = []benchCase{
	{[]string{"Payment gateway - charge declined", "ERROR PG-3318: issuer timeout", "Merchant: Kestrel Books", "Retry window: 45 minutes"},
		"Our charges are failing. Decision: switch Kestrel Books to the backup gateway tonight.",
		"What was the error code on the payment gateway screenshot, and how long was the retry window?",
		[]string{"PG-3318", "45"}},
	{[]string{"Build pipeline #8812 failed", "Step: integration-tests", "Failing test: TestLedgerRounding", "Runner: ci-mac-04"},
		"The nightly build broke. Decision: mark the flaky test as skipped until Monday.",
		"In the build failure screenshot, which test failed and on which runner?",
		[]string{"TestLedgerRounding", "ci-mac-04"}},
	{[]string{"Invoice INV-20419", "Vendor: Larkspur Cloud", "Amount due: EUR 7,940.50", "Due date: 2027-01-15"},
		"This invoice came in. Decision: approve it but ask for a December breakdown.",
		"What was the invoice number on the vendor invoice screenshot, and the amount due?",
		[]string{"INV-20419", "7,940.50"}},
	{[]string{"Database monitor - replica lag alert", "Cluster: orders-db-3", "Lag: 214 seconds", "Threshold: 60 seconds"},
		"Replica lag alert fired. Decision: move reporting queries off the replica.",
		"Which cluster was in the replica lag screenshot, and how many seconds of lag did it show?",
		[]string{"orders-db-3", "214"}},
	{[]string{"Feature flag: checkout-v2", "Rollout: 35 percent", "Owner: Priya Raman", "Kill switch: CK-77"},
		"Here is the flag setup. Decision: keep the rollout where it is until the A/B test ends.",
		"In the feature flag screenshot, what was the rollout percentage and who was the owner?",
		[]string{"35", "Priya Raman"}},
	{[]string{"Crash report - mobile app 4.12.1", "Exception: NullPointer in CartSyncWorker", "Devices affected: 1,283", "First seen: 2026-12-02"},
		"Crash spike in the app. Decision: pause the staged rollout.",
		"From the crash report screenshot, which app version was it and how many devices were affected?",
		[]string{"4.12.1", "1,283"}},
	{[]string{"DNS change request DCR-5521", "Record: api.northwind.example", "New target: 203.0.113.48", "TTL: 300"},
		"DNS change for the API. Decision: schedule it for the Saturday window.",
		"What was the change request number in the DNS screenshot, and the new target address?",
		[]string{"DCR-5521", "203.0.113.48"}},
	{[]string{"Load test summary", "Peak: 4,600 requests per second", "p99 latency: 812 ms", "Errors: 0.7 percent"},
		"Load test results. Decision: add two more app servers before launch.",
		"In the load test screenshot, what was the p99 latency and the peak requests per second?",
		[]string{"812", "4,600"}},
	{[]string{"Certificate expiry warning", "Domain: shop.fernhill.example", "Expires: 2027-02-03", "Issuer: Example Trust CA R7"},
		"Certificate warning. Decision: renew it this week instead of waiting for auto-renew.",
		"Which domain was in the certificate warning screenshot, and when did it expire?",
		[]string{"shop.fernhill.example", "2027-02-03"}},
	{[]string{"Support ticket #66173", "Customer: Okafor Logistics", "Plan: Business annual", "Issue: export stuck at 92 percent"},
		"Support ticket from a big customer. Decision: give them a manual export today.",
		"In the support ticket screenshot, what was the ticket number and where was the export stuck?",
		[]string{"66173", "92"}},
}

// TestBenchmark measures, with the real Claude Code program, how often a
// brand-new session recalls details that appeared only inside a screenshot,
// with and without Attachment Memory, and how much context the plugin adds.
// It runs only when AM_BENCH_OUT is set and uses some Claude allowance.
func TestBenchmark(t *testing.T) {
	out := os.Getenv("AM_BENCH_OUT")
	if out == "" {
		t.Skip("set AM_BENCH_OUT to run the benchmark")
	}
	l := newLab(t)

	// Without the plugin: a bare project, no hooks, no note tools.
	bare := l.project + "-bare"
	os.MkdirAll(bare+"/.git", 0o700)
	withPlugin := l.args
	without := []string{"--setting-sources", "project", "--strict-mcp-config"}

	type result struct {
		Question  string   `json:"question"`
		Want      []string `json:"want"`
		With      string   `json:"with_plugin"`
		Without   string   `json:"without_plugin"`
		WithOK    int      `json:"with_plugin_facts_right"`
		WithoutOK int      `json:"without_plugin_facts_right"`
	}
	var results []result

	for i, c := range benchCases {
		l.args = withPlugin
		l.ask(l.project, "", c.message+" Just acknowledge in one sentence; do not run any commands.", testkit.TextPNG(c.lines...))
		t.Logf("pasted %d of %d", i+1, len(benchCases))
	}
	notes := l.notes()
	noted := 0
	for _, n := range notes {
		if n.HasNote() {
			noted++
		}
	}

	ask := "I am not sending the screenshot again. " + "%s Answer in one sentence."
	for _, c := range benchCases {
		r := result{Question: c.question, Want: c.want}
		l.args = withPlugin
		r.With = l.ask(l.project, "", fmt.Sprintf(ask, c.question)).Text
		l.args = without
		r.Without = l.ask(bare, "", fmt.Sprintf(ask, c.question)).Text
		for _, w := range c.want {
			if strings.Contains(r.With, w) {
				r.WithOK++
			}
			if strings.Contains(r.Without, w) {
				r.WithoutOK++
			}
		}
		results = append(results, r)
	}

	// Context added: the same plain message, with and without the plugin.
	l.args = withPlugin
	plainWith := inputTokens(l.ask(l.project, "", "Say OK.").Raw)
	l.args = without
	plainWithout := inputTokens(l.ask(bare, "", "Say OK.").Raw)
	l.args = withPlugin

	var with, wout, total int
	for _, r := range results {
		with += r.WithOK
		wout += r.WithoutOK
		total += len(r.Want)
	}
	report := map[string]any{
		"model":                      "haiku (Claude Code -p)",
		"screenshots":                len(benchCases),
		"notes_written":              noted,
		"facts_asked":                total,
		"facts_right_with_plugin":    with,
		"facts_right_without_plugin": wout,
		"input_tokens_plain_message": map[string]int{"with_plugin": plainWith, "without_plugin": plainWithout},
		"results":                    results,
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(out, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("notes %d/%d, facts right with plugin %d/%d, without %d/%d, input tokens %d vs %d",
		noted, len(benchCases), with, total, wout, total, plainWith, plainWithout)
}

// inputTokens adds up the input the model read for one reply, cached or not.
func inputTokens(raw string) int {
	sc := bufio.NewScanner(strings.NewReader(raw))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	total := 0
	for sc.Scan() {
		var line struct {
			Type  string `json:"type"`
			Usage struct {
				Input       int `json:"input_tokens"`
				CacheCreate int `json:"cache_creation_input_tokens"`
				CacheRead   int `json:"cache_read_input_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Type == "result" {
			total = line.Usage.Input + line.Usage.CacheCreate + line.Usage.CacheRead
		}
	}
	return total
}
