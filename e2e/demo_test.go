//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestDemoRecording runs the README demo with the real Claude Code program and
// writes what was really said to AM_DEMO_OUT, from which the demo GIF is drawn.
// It runs only when AM_DEMO_OUT is set.
func TestDemoRecording(t *testing.T) {
	out := os.Getenv("AM_DEMO_OUT")
	if out == "" {
		t.Skip("set AM_DEMO_OUT to record the demo")
	}
	picture, err := os.ReadFile(filepath.Join("..", "docs", "demo", "upload-error.png"))
	if err != nil {
		t.Fatal(err)
	}
	l := newLab(t)

	first := "This upload failed. Let's raise the vol-7 quota to 80 GB. Don't change anything, just confirm the plan in two sentences."
	one := l.ask(l.project, "", first, picture)
	notes := l.notes()
	if len(notes) != 1 {
		t.Fatalf("want 1 note after the paste, got %d", len(notes))
	}

	second := "What was that storage error, and what did we decide? Answer in two sentences."
	two := l.ask(l.project, "", second)
	mustContain(t, "the new session's answer", two.Text, "4471", "vol-7", "80")

	note := notes[0]
	record, _ := json.MarshalIndent(map[string]any{
		"first":  map[string]string{"prompt": first, "answer": one.Text},
		"second": map[string]string{"prompt": second, "answer": two.Text},
		"note": map[string]string{
			"id": fmt.Sprintf("A-%04d", note.ID), "title": note.Title, "showed": note.Showed,
			"details": note.Details, "why": note.Why, "outcome": note.Outcome,
		},
	}, "", "  ")
	if err := os.WriteFile(out, record, 0o600); err != nil {
		t.Fatal(err)
	}
}
