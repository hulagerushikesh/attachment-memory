package store

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func picture(fp, when string) Spotted {
	return Spotted{Kind: "picture", MediaType: "image/png", Fingerprint: fp, Bytes: 1000, Width: 10, Height: 10, MessageTime: when, Position: 1}
}

func see(t *testing.T, st *Store, fp, folder, session, when string) Item {
	t.Helper()
	if _, _, err := st.GetSession(session, "test"); err != nil {
		t.Fatal(err)
	}
	item, _, err := st.RecordSighting(picture(fp, when), folder, session, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func note(t *testing.T, st *Store, id int64, title, details string) Item {
	t.Helper()
	item, _, err := st.SaveNote(id, Fields{Title: title, Showed: "a thing", Details: details, Why: "to test", Outcome: "nothing yet"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestSamePictureTwiceIsOneNote(t *testing.T) {
	st := open(t)
	first := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, first.ID, "Error screen", "ERROR 4471")
	second := see(t, st, "fp1", "/p/a", "s2", "2026-11-29T10:00:00Z")
	if second.ID != first.ID {
		t.Fatalf("second paste made a new item: %d vs %d", second.ID, first.ID)
	}
	if second.TimesSeen != 2 {
		t.Errorf("times seen = %d, want 2", second.TimesSeen)
	}
	if second.Title != "Error screen" {
		t.Errorf("note was lost on the second paste")
	}
	items, _ := st.List("", false, 0)
	if len(items) != 1 {
		t.Errorf("%d items, want 1", len(items))
	}
}

func TestSameSightingReadTwiceCountsOnce(t *testing.T) {
	st := open(t)
	see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	again := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	if again.TimesSeen != 1 {
		t.Errorf("times seen = %d, want 1", again.TimesSeen)
	}
}

func TestSamePictureInAnotherProjectIsSeparate(t *testing.T) {
	st := open(t)
	a := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	b := see(t, st, "fp1", "/p/b", "s2", "2026-11-28T11:00:00Z")
	if a.ID == b.ID {
		t.Error("two projects shared one note")
	}
}

func TestPartialUpdateKeepsOtherFields(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, item.ID, "Error screen", "ERROR 4471")
	updated, created, err := st.SaveNote(item.ID, Fields{Outcome: "Quota raised to 50 GB"}, "test")
	if err != nil || created {
		t.Fatalf("update failed: created=%v err=%v", created, err)
	}
	if updated.Details != "ERROR 4471" || updated.Outcome != "Quota raised to 50 GB" || updated.Updates != 1 {
		t.Errorf("update lost or missed fields: %+v", updated)
	}
}

func TestSecretsNeverReachTheStore(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	saved := note(t, st, item.ID, "Settings page", "api_key: sk-live-abcdefghijklmnop123456")
	if strings.Contains(saved.Details, "abcdefghijklmnop") {
		t.Errorf("secret stored: %q", saved.Details)
	}
	if saved.SecretsRemoved == 0 {
		t.Error("removal was not counted")
	}
	found, _ := st.Search("abcdefghijklmnop123456", "", 10)
	if len(found) != 0 {
		t.Error("secret is searchable")
	}
}

func TestSearchScopesByWindowsFolder(t *testing.T) {
	st := open(t)
	a := see(t, st, "fp1", `C:\p\a`, "s1", "2026-11-28T10:00:00Z")
	note(t, st, a.ID, "Quota error", "ERROR 4471 on vol-7")
	sub := see(t, st, "fp2", `C:\p\a\sub`, "s1", "2026-11-28T10:01:00Z")
	note(t, st, sub.ID, "Nested", "ERROR 4471 again")
	b := see(t, st, "fp3", `C:\p\ab`, "s2", "2026-11-28T10:02:00Z")
	note(t, st, b.ID, "Other project", "ERROR 4471 elsewhere")
	if in, _ := st.Search("4471", `C:\p\a`, 10); len(in) != 2 {
		t.Errorf("Windows folder search found %d, want 2", len(in))
	}
}

func TestSearchScopesByFolder(t *testing.T) {
	st := open(t)
	a := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, a.ID, "Quota error", "ERROR 4471 on vol-7")
	sub := see(t, st, "fp2", "/p/a/sub", "s1", "2026-11-28T10:01:00Z")
	note(t, st, sub.ID, "Nested", "ERROR 4471 again")
	b := see(t, st, "fp3", "/p/ab", "s2", "2026-11-28T10:02:00Z")
	note(t, st, b.ID, "Other project", "ERROR 4471 elsewhere")

	in, _ := st.Search("4471", "/p/a", 10)
	if len(in) != 2 {
		t.Errorf("folder search found %d, want 2 (the folder and the one inside it, not /p/ab)", len(in))
	}
	all, _ := st.Search("4471", "", 10)
	if len(all) != 3 {
		t.Errorf("search of every project found %d, want 3", len(all))
	}
	if none, _ := st.Search("4471 nonexistentword", "", 10); len(none) != 0 {
		t.Error("search should need every word")
	}
	if prefix, _ := st.Search("quot", "", 10); len(prefix) != 1 {
		t.Errorf("start-of-word search found %d, want 1", len(prefix))
	}
	if odd, err := st.Search(`"vol-7" OR (`, "", 10); err != nil {
		t.Errorf("odd characters broke search: %v (%d)", err, len(odd))
	}
}

func TestDeleteRemovesEverything(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, item.ID, "Quota error", "ERROR 4471")
	if err := st.Delete(item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(item.ID); err != ErrNotFound {
		t.Errorf("item still there: %v", err)
	}
	if found, _ := st.Search("4471", "", 10); len(found) != 0 {
		t.Error("deleted note is still searchable")
	}
	var n int
	st.db.QueryRow(`SELECT COUNT(*) FROM sighting`).Scan(&n)
	if n != 0 {
		t.Error("history survived the delete")
	}
	st.db.QueryRow(`SELECT COUNT(*) FROM event WHERE attachment_id=?`, item.ID).Scan(&n)
	if n != 0 {
		t.Error("events survived the delete")
	}
}

func TestOldNotesExpireAndPinnedStay(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	st.Now = func() time.Time { return now.AddDate(0, 0, -100) }
	old := see(t, st, "fp1", "/p/a", "s1", "2026-08-20T10:00:00Z")
	note(t, st, old.ID, "Old", "x1")
	pinned := see(t, st, "fp2", "/p/a", "s1", "2026-08-20T10:01:00Z")
	note(t, st, pinned.ID, "Old but pinned", "x2")
	st.Pin(pinned.ID, true)
	st.Now = func() time.Time { return now.AddDate(0, 0, -10) }
	recent := see(t, st, "fp3", "/p/a", "s2", "2026-11-18T10:00:00Z")
	note(t, st, recent.ID, "Recent", "x3")

	st.Now = func() time.Time { return now }
	removed, _, err := st.Cleanup(90, 20)
	if err != nil || removed != 1 {
		t.Fatalf("removed %d (err %v), want 1", removed, err)
	}
	if _, err := st.Get(old.ID); err != ErrNotFound {
		t.Error("old note was kept")
	}
	if _, err := st.Get(pinned.ID); err != nil {
		t.Error("pinned note was deleted")
	}
	if _, err := st.Get(recent.ID); err != nil {
		t.Error("recent note was deleted")
	}
}

func TestOpeningANoteKeepsItAlive(t *testing.T) {
	st := open(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	st.Now = func() time.Time { return now.AddDate(0, 0, -100) }
	item := see(t, st, "fp1", "/p/a", "s1", "2026-08-20T10:00:00Z")
	note(t, st, item.ID, "Old", "x1")
	st.Now = func() time.Time { return now.AddDate(0, 0, -5) }
	if _, err := st.Open(item.ID, "user"); err != nil {
		t.Fatal(err)
	}
	st.Now = func() time.Time { return now }
	if removed, _, _ := st.Cleanup(90, 20); removed != 0 {
		t.Error("a recently opened note expired")
	}
}

func TestSizeCapDropsLeastRecentlyUsedFirst(t *testing.T) {
	st := open(t)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	big := strings.Repeat("lorem ipsum dolor sit amet ", 140) // just under the field limit
	var ids []int64
	for i := 0; i < 400; i++ {
		i := i
		st.Now = func() time.Time { return base.Add(time.Duration(i) * time.Minute) }
		item := see(t, st, "fp"+string(rune('a'+i%26))+time.Duration(i).String(), "/p/a", "s1", st.stamp())
		note(t, st, item.ID, "Note", big)
		ids = append(ids, item.ID)
	}
	st.Pin(ids[0], true)
	// Clean-up works within a time budget and carries on at the next start,
	// so on a slow machine it may take more than one round.
	removed := 0
	for round := 0; round < 20; round++ {
		n, finished, err := st.Cleanup(90, 1)
		if err != nil {
			t.Fatal(err)
		}
		removed += n
		if finished {
			break
		}
	}
	if removed == 0 {
		t.Fatal("nothing removed over the cap")
	}
	if st.SizeBytes() > 1024*1024 {
		t.Errorf("store is still %d bytes", st.SizeBytes())
	}
	if _, err := st.Get(ids[0]); err != nil {
		t.Error("pinned note was dropped for size")
	}
	if _, err := st.Get(ids[1]); err != ErrNotFound {
		t.Error("the oldest unpinned note should go first")
	}
	if _, err := st.Get(ids[len(ids)-1]); err != nil {
		t.Error("the newest note should stay")
	}
}

func TestAskingForMissingNotesStopsAfterTwoTries(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	for try := 1; try <= MaxTries; try++ {
		asks, err := st.Pending("s1", try, true, 8)
		if err != nil || len(asks) != 1 || asks[0].Reason != "new" {
			t.Fatalf("try %d: asks=%v err=%v", try, asks, err)
		}
		st.MarkAsked("s1", try, asks)
	}
	asks, _ := st.Pending("s1", 3, true, 8)
	if len(asks) != 0 {
		t.Errorf("asked a third time")
	}
	got, _ := st.Get(item.ID)
	if !got.Missed {
		t.Error("not marked missed")
	}
	stats, _ := st.Stats("")
	if stats.Spotted != 1 || stats.Noted != 0 || stats.Missed != 1 {
		t.Errorf("stats = %+v", stats)
	}
	// A late note still counts and clears the miss.
	note(t, st, item.ID, "Late", "x")
	stats, _ = st.Stats("")
	if stats.Noted != 1 || stats.Missed != 0 || stats.CaptureRate() != 100 {
		t.Errorf("stats after late note = %+v", stats)
	}
}

func TestNoAskOnceTheNoteExists(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, item.ID, "Done", "x")
	if asks, _ := st.Pending("s1", 1, true, 8); len(asks) != 0 {
		t.Errorf("asked about an attachment that has a note: %+v", asks)
	}
}

func TestSharedAgainInALaterSessionAsksOnce(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	note(t, st, item.ID, "Quota error", "ERROR 4471")
	see(t, st, "fp1", "/p/a", "s2", "2026-11-29T10:00:00Z")
	asks, _ := st.Pending("s2", 1, true, 8)
	if len(asks) != 1 || asks[0].Reason != "again" {
		t.Fatalf("asks = %+v", asks)
	}
	st.MarkAsked("s2", 1, asks)
	if asks, _ := st.Pending("s2", 2, true, 8); len(asks) != 0 {
		t.Error("asked twice about a re-shared attachment")
	}
}

func TestRefreshIsAskedAfterEnoughRepliesAndNotNagged(t *testing.T) {
	st := open(t)
	item := see(t, st, "fp1", "/p/a", "s1", "2026-11-28T10:00:00Z")
	st.AddReply("s1") // reply 1
	note(t, st, item.ID, "Quota error", "ERROR 4471")
	if asks, _ := st.Pending("s1", 5, true, 8); len(asks) != 0 {
		t.Error("asked for a refresh too early")
	}
	asks, _ := st.Pending("s1", 9, true, 8)
	if len(asks) != 1 || asks[0].Reason != "refresh" {
		t.Fatalf("asks at reply 9 = %+v", asks)
	}
	st.MarkAsked("s1", 9, asks)
	if asks, _ := st.Pending("s1", 12, true, 8); len(asks) != 0 {
		t.Error("nagged for a refresh")
	}
	if asks, _ := st.Pending("s1", 9, false, 8); len(asks) != 0 {
		t.Error("refresh asked while switched off")
	}
}

func TestBacklogIsNeverAskedAboutOrCounted(t *testing.T) {
	st := open(t)
	st.GetSession("s1", "test")
	if _, _, err := st.RecordSighting(picture("old", "2026-10-01T10:00:00Z"), "/p/a", "s1", "test", true); err != nil {
		t.Fatal(err)
	}
	if asks, _ := st.Pending("s1", 1, true, 8); len(asks) != 0 {
		t.Errorf("asked about a backlog attachment")
	}
	stats, _ := st.Stats("")
	if stats.Spotted != 0 || stats.Backlog != 1 {
		t.Errorf("stats = %+v", stats)
	}
}

func TestLabels(t *testing.T) {
	for _, in := range []string{"A-0042", "a-42", "42", " A-0042 "} {
		if id, err := ParseLabel(in); err != nil || id != 42 {
			t.Errorf("ParseLabel(%q) = %d, %v", in, id, err)
		}
	}
	if _, err := ParseLabel("nope"); err == nil {
		t.Error("accepted a bad id")
	}
	if Label(42) != "A-0042" {
		t.Error(Label(42))
	}
}

func TestCleanupWorksOffABigBacklogInSteps(t *testing.T) {
	st := open(t)
	defer func(n int) { CleanupLimit = n }(CleanupLimit)
	CleanupLimit = 30
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	st.Now = func() time.Time { return now.AddDate(0, 0, -100) }
	for i := 0; i < 70; i++ {
		item := see(t, st, fmt.Sprintf("fp%d", i), "/p/a", "s1", fmt.Sprintf("2026-08-20T10:%02d:00Z", i%60))
		note(t, st, item.ID, "Old", "x")
		st.Event("opened", "", item.ID, "")
	}
	st.Now = func() time.Time { return now }
	for run, want := range []int{30, 30, 10} {
		removed, finished, err := st.Cleanup(90, 20)
		if err != nil || removed != want || finished != (run == 2) {
			t.Fatalf("run %d removed %d, finished %v (err %v), want %d", run, removed, finished, err, want)
		}
	}
	defer func(d time.Duration) { CleanupBudget = d }(CleanupBudget)
	CleanupBudget = 0
	if removed, finished, _ := st.Cleanup(90, 20); removed != 0 || finished {
		t.Errorf("with no time left, nothing should be removed and the run left unfinished")
	}
	var left int
	st.db.QueryRow(`SELECT COUNT(*) FROM event WHERE attachment_id IS NOT NULL`).Scan(&left)
	if left != 0 {
		t.Errorf("%d history rows of deleted notes were kept", left)
	}
	if got, _ := st.Stats(""); got.Expired != 70 {
		t.Errorf("expired count %d, want 70", got.Expired)
	}
}

func TestFolderMatchingTakesInsideFoldersOnly(t *testing.T) {
	st := open(t)
	for i, folder := range []string{"/p/a", "/p/a/sub", `C:\p\a\sub`, "/p/ab", "/p/a_b", "/p/a0", `C:\p\a`} {
		item := see(t, st, fmt.Sprintf("fp%d", i), folder, "s1", "2026-11-28T10:00:00Z")
		note(t, st, item.ID, folder, "x")
	}
	names := func(folder string) string {
		items, _ := st.List(folder, true, 0)
		var got []string
		for _, it := range items {
			got = append(got, it.Folder)
		}
		sort.Strings(got)
		return strings.Join(got, " ")
	}
	if got := names("/p/a"); got != "/p/a /p/a/sub" {
		t.Errorf("/p/a matched %q", got)
	}
	if got := names(`C:\p\a`); got != `C:\p\a C:\p\a\sub` {
		t.Errorf(`C:\p\a matched %q`, got)
	}
	if n, _ := st.Count("/p/a_b"); n != 1 {
		t.Errorf("/p/a_b counted %d, want 1", n)
	}
}

// On a new computer the first session start and the note tools open the
// store at the same moment. Neither may fail.
func TestNewStoreOpenedByManyAtOnce(t *testing.T) {
	for round := 0; round < 20; round++ {
		path := filepath.Join(t.TempDir(), "notes.db")
		start, results := make(chan struct{}), make(chan error, 6)
		for i := 0; i < cap(results); i++ {
			go func() {
				<-start
				st, err := Open(path)
				if err == nil {
					err = st.Close()
				}
				results <- err
			}()
		}
		close(start)
		for i := 0; i < cap(results); i++ {
			if err := <-results; err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
}
