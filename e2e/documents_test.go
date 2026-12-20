//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"attachment-memory/internal/store"
	"attachment-memory/internal/testkit"
)

// TestDocuments is the proof for things other than pictures: a PDF attached
// to a message, a file named from outside the project, and a PDF named from
// outside the project. Each must be noted, and the first two recalled by a
// brand-new session that is not given them again.
func TestDocuments(t *testing.T) {
	l := newLab(t)
	outside := filepath.Join(filepath.Dir(l.project), "Downloads")
	os.MkdirAll(outside, 0o700)

	t.Run("PDF attached to a message", func(t *testing.T) {
		pdf := testkit.TextPDF(
			"Purchase order PO-6612",
			"Vendor: Kestrel Parts Ltd",
			"Total due: 18,450 EUR by 2026-12-15",
		)
		first := l.ask(l.project, "",
			"This purchase order came in. Say in one sentence what is due and when. "+
				"Decision: we pay it on 2026-12-10 from the operations budget. Just acknowledge; do not run any commands.",
			pdf)
		t.Logf("first session said: %s", first.Text)
		it := only(t, l, "document")
		if !it.HasNote() {
			t.Fatalf("CAPTURE FAILED for the attached PDF.\n%s", tail(first.Raw))
		}
		t.Logf("note written:\n%s", whole(it))
		mustContain(t, "the note", whole(it), "PO-6612", "18,450")

		again := l.ask(l.project, "",
			"In an earlier session I sent a purchase order PDF. I am not sending it again. "+
				"What was the PO number, the amount, and when did we decide to pay? One sentence.")
		t.Logf("new session said: %s", again.Text)
		mustContain(t, "the new session's answer", again.Text, "PO-6612", "18,450", "12-10")
	})

	t.Run("File named from outside the project", func(t *testing.T) {
		log := filepath.Join(outside, "deploy-2026-11-27.log")
		os.WriteFile(log, []byte("2026-11-27 09:12 deploy job 3318 FAILED: migration 0042_add_index timed out after 600s on db-replica-2\n"), 0o600)
		first := l.ask(l.project, "",
			"Here is the log from yesterday: @"+log+" . Say in one sentence what failed. "+
				"Decision: we rerun migration 0042 on db-replica-1 instead. Just acknowledge; do not run any commands.")
		t.Logf("first session said: %s", first.Text)
		it := only(t, l, "file")
		if !it.HasNote() {
			t.Fatalf("CAPTURE FAILED for the named file.\n%s", tail(first.Raw))
		}
		t.Logf("note written:\n%s", whole(it))
		mustContain(t, "the note", whole(it), "3318", "0042")

		// The original is deleted, so the new session can only know it from the note.
		os.Remove(log)
		again := l.ask(l.project, "",
			"Yesterday I shared a deploy log file. I am not sharing it again and it has been deleted. "+
				"Which job failed, on which migration, and what did we decide? One sentence.")
		t.Logf("new session said: %s", again.Text)
		mustContain(t, "the new session's answer", again.Text, "3318", "0042", "replica-1")
	})

	t.Run("PDF named from outside the project", func(t *testing.T) {
		pdf := filepath.Join(outside, "contract-summary.pdf")
		os.WriteFile(pdf, testkit.TextPDF("Contract C-5520 renewal", "Notice period: 60 days"), 0o600)
		first := l.ask(l.project, "",
			"Keep this for later: @"+pdf+" . Decision: legal reviews it on Friday. Acknowledge in five words; do not run any commands.")
		t.Logf("first session said: %s", first.Text)
		var it *store.Item
		for _, x := range l.notes() {
			x := x
			if x.Name == "contract-summary.pdf" {
				it = &x
			}
		}
		if it == nil {
			t.Fatal("the named PDF was not spotted")
		}
		if !it.HasNote() {
			t.Fatalf("CAPTURE FAILED for the named PDF.\n%s", tail(first.Raw))
		}
		t.Logf("note written:\n%s", whole(*it))
		mustContain(t, "the note", whole(*it), "Friday")
	})

	t.Run("Files inside the project are left alone", func(t *testing.T) {
		readme := filepath.Join(l.project, "NOTES.md")
		os.WriteFile(readme, []byte("Project notes: build with make.\n"), 0o600)
		before := len(l.notes())
		l.ask(l.project, "", "Read @NOTES.md and reply with its first word only.")
		if after := len(l.notes()); after != before {
			t.Errorf("a file inside the project was recorded as shared (%d -> %d)", before, after)
		}
	})

	stats, _ := l.store().Stats("")
	t.Logf("capture rate in this run: %.0f%% (%d of %d)", stats.CaptureRate(), stats.Noted, stats.Spotted)
	if stats.CaptureRate() < 100 {
		t.Errorf("capture rate %.0f%%, want 100%%", stats.CaptureRate())
	}
}

// only returns the single most recent attachment of a kind.
func only(t *testing.T, l *lab, kind string) store.Item {
	t.Helper()
	var found []store.Item
	for _, it := range l.notes() {
		if it.Kind == kind {
			found = append(found, it)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d attachments of kind %q recorded, want 1", len(found), kind)
	}
	return found[0]
}
