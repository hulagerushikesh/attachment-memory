package store

import (
	"errors"
	"strings"
	"testing"
)

func decide(t *testing.T, st *Store, f DecisionFields, folder string) Decision {
	t.Helper()
	d, _, err := st.SaveDecision(f, folder, "s1", "test")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDecisionsAreKeptPerProjectAndReplacedNotLost(t *testing.T) {
	st := open(t)
	pg := decide(t, st, DecisionFields{Title: "Use Postgres, not SQLite", Why: "several writers", Details: "Postgres 17 on db-main"}, "/p/shop")
	decide(t, st, DecisionFields{Title: "No Redis", Status: "ruled out", Why: "ops won't run it"}, "/p/shop")
	decide(t, st, DecisionFields{Title: "Ship on Friday"}, "/p/other")

	if pg.Label() != "D-0001" || pg.Status != Agreed {
		t.Fatalf("first decision is %s %q", pg.Label(), pg.Status)
	}
	got, _ := st.Decisions("/p/shop", "", false, 0)
	if len(got) != 2 || st.DecisionCount("/p/shop") != 2 {
		t.Fatalf("shop has %d decisions, want 2", len(got))
	}

	// A change of mind keeps the old decision, marked and linked.
	sqlite := decide(t, st, DecisionFields{Title: "Use SQLite after all", Why: "one writer in the end", Replaces: pg.ID}, "/p/shop")
	old, _ := st.GetDecision(pg.ID)
	if old.Status != Replaced || old.ReplacedBy != sqlite.ID {
		t.Fatalf("the old decision is %q, replaced by %d", old.Status, old.ReplacedBy)
	}
	current, _ := st.Decisions("/p/shop", "", false, 0)
	for _, d := range current {
		if d.ID == pg.ID {
			t.Fatal("a replaced decision is still listed as current")
		}
	}
	all, _ := st.Decisions("/p/shop", "", true, 0)
	if len(all) != 3 {
		t.Fatalf("with history there are %d decisions, want 3", len(all))
	}

	// Replacing a decision from another project is refused.
	if _, _, err := st.SaveDecision(DecisionFields{Title: "x", Replaces: sqlite.ID}, "/p/other", "s1", "test"); err == nil {
		t.Error("a decision replaced one from another project")
	}

	// Deleting the newer decision brings the older one back.
	if err := st.DeleteDecision(sqlite.ID); err != nil {
		t.Fatal(err)
	}
	if back, _ := st.GetDecision(pg.ID); back.Status != Agreed || back.ReplacedBy != 0 {
		t.Errorf("after deleting its successor the old decision is %q", back.Status)
	}
	if err := st.DeleteDecision(sqlite.ID); !errors.Is(err, ErrNoDecision) {
		t.Errorf("deleting twice gave %v", err)
	}
}

func TestDecisionSearchStatusAndUpdates(t *testing.T) {
	st := open(t)
	d := decide(t, st, DecisionFields{Title: "Pricing", Status: "parked", Why: "decide after the beta"}, "/p/a")
	if d.Status != OpenIssue {
		t.Fatalf("parked became %q", d.Status)
	}
	if _, _, err := st.SaveDecision(DecisionFields{Title: "x", Status: "maybe"}, "/p/a", "s1", "test"); err == nil {
		t.Error("an unknown status was accepted")
	}
	if _, _, err := st.SaveDecision(DecisionFields{Title: "  "}, "/p/a", "s1", "test"); err == nil {
		t.Error("a decision without a title was accepted")
	}
	if _, _, err := st.SaveDecision(DecisionFields{Title: "x"}, "", "s1", "test"); err == nil {
		t.Error("a decision without a project was accepted")
	}

	// An update changes only the fields given, and keeps the status unless told.
	up, created, err := st.SaveDecision(DecisionFields{ID: d.ID, Details: "beta ends 2027-03-01"}, "", "s1", "test")
	if err != nil || created || up.Title != "Pricing" || up.Status != OpenIssue || up.Details != "beta ends 2027-03-01" {
		t.Fatalf("update gave %+v created=%v err=%v", up, created, err)
	}
	up, _, _ = st.SaveDecision(DecisionFields{ID: d.ID, Status: "agreed", Title: "Pricing: 9 EUR a month"}, "", "s1", "test")
	if up.Status != Agreed {
		t.Errorf("status after update is %q", up.Status)
	}

	found, _ := st.Decisions("/p/a", "eur MONTH", false, 0)
	if len(found) != 1 {
		t.Errorf("search found %d, want 1", len(found))
	}
	if none, _ := st.Decisions("/p/a", "100%", false, 0); len(none) != 0 {
		t.Error("a percent sign matched everything")
	}
	if inside, _ := st.Decisions("/p", "", false, 0); len(inside) != 1 {
		t.Error("a parent folder does not see its project's decisions")
	}
	if other, _ := st.Decisions("/p/ab", "", false, 0); len(other) != 0 {
		t.Error("a similarly named folder sees another project's decisions")
	}
}

func TestDecisionsKeepNoSecretsAndGoWithTheirFolder(t *testing.T) {
	st := open(t)
	key := "sk-ant-api03-" + strings.Repeat("a1B2c3D4", 8)
	d := decide(t, st, DecisionFields{Title: "Rotate the API key", Details: "old key " + key}, "/p/a")
	if strings.Contains(d.Details, key) || d.SecretsRemoved == 0 {
		t.Fatalf("a secret reached the store: %q", d.Details)
	}
	decide(t, st, DecisionFields{Title: "Keep"}, "/p/b")
	if _, err := st.DeleteFolder("/p/a"); err != nil {
		t.Fatal(err)
	}
	if st.DecisionCount("/p/a") != 0 || st.DecisionCount("/p/b") != 1 {
		t.Error("deleting a folder's notes did not take exactly its decisions")
	}
	if _, err := ParseDecisionLabel("A-0001"); err == nil {
		t.Error("an attachment id was read as a decision id")
	}
	if id, err := ParseDecisionLabel("d-0012"); err != nil || id != 12 {
		t.Errorf("d-0012 read as %d %v", id, err)
	}
}
