// Package store is the one local file that holds every attachment note.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"attachment-memory/internal/secrets"

	_ "modernc.org/sqlite"
)

// Limits on what one note may hold.
const (
	maxTitle = 200
	maxField = 4000
	// MaxTries is how often the assistant is asked for a missing note.
	MaxTries = 2
)

// ErrNotFound means no attachment has that id.
var ErrNotFound = errors.New("no attachment note with that id")

// Store wraps the database file.
type Store struct {
	db  *sql.DB
	Now func() time.Time
}

// Spotted is one attachment found in a session record.
type Spotted struct {
	Kind        string // picture, document, file, link, video
	MediaType   string
	Fingerprint string
	Name        string
	Path        string // where a named file lives; used to skip project files, never stored
	URL         string
	Bytes       int64
	Width       int
	Height      int
	MessageTime string // when the user sent it, RFC 3339
	Position    int    // 1 for the first attachment in that message
}

// Item is an attachment and, once written, its note.
type Item struct {
	ID          int64
	Fingerprint string
	Folder      string
	Kind        string
	MediaType   string
	Name        string
	URL         string
	Bytes       int64
	Width       int
	Height      int
	FirstSeen   time.Time
	LastSeen    time.Time
	TimesSeen   int
	Tries       int
	Missed      bool
	Backlog     bool

	Title   string
	Showed  string
	Details string
	Why     string
	Outcome string

	NoteSession    string
	NoteTool       string
	NoteCreated    *time.Time
	NoteUpdated    *time.Time
	LastUsed       time.Time
	Pinned         bool
	SecretsRemoved int
	Updates        int
}

// HasNote reports whether the note has been written.
func (i Item) HasNote() bool { return i.NoteCreated != nil }

// Label is the id shown to people and to the assistant, such as A-0042.
func (i Item) Label() string { return Label(i.ID) }

// Label formats an id.
func Label(id int64) string { return fmt.Sprintf("A-%04d", id) }

// ParseLabel reads "A-0042", "a-42" or "42".
func ParseLabel(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	s = strings.TrimPrefix(s, "A-")
	s = strings.TrimPrefix(s, "A")
	var id int64
	if _, err := fmt.Sscanf(s, "%d", &id); err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not a note id (expected something like A-0042)", s)
	}
	return id, nil
}

// Session is what we remember about one assistant session.
type Session struct {
	ID          string
	Tool        string
	ScanOffset  int64
	Replies     int
	IndexFolder string
	FirstSeen   time.Time
	TurnStarted time.Time // when the user's latest message began; zero if unknown
}

// Fields are the parts of a note the assistant writes. Empty fields leave
// the existing text alone, so a note can be updated one part at a time.
type Fields struct {
	Title   string
	Showed  string
	Details string
	Why     string
	Outcome string
}

const schema = `
CREATE TABLE IF NOT EXISTS attachment (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  fingerprint TEXT NOT NULL,
  folder TEXT NOT NULL,
  kind TEXT NOT NULL,
  media_type TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL DEFAULT '',
  bytes INTEGER NOT NULL DEFAULT 0,
  width INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  times_seen INTEGER NOT NULL DEFAULT 0,
  tries INTEGER NOT NULL DEFAULT 0,
  missed INTEGER NOT NULL DEFAULT 0,
  backlog INTEGER NOT NULL DEFAULT 0,
  title TEXT NOT NULL DEFAULT '',
  showed TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '',
  why TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL DEFAULT '',
  note_session TEXT NOT NULL DEFAULT '',
  note_tool TEXT NOT NULL DEFAULT '',
  note_created TEXT,
  note_updated TEXT,
  last_used TEXT NOT NULL,
  pinned INTEGER NOT NULL DEFAULT 0,
  secrets_removed INTEGER NOT NULL DEFAULT 0,
  updates INTEGER NOT NULL DEFAULT 0,
  UNIQUE(fingerprint, folder)
);
CREATE INDEX IF NOT EXISTS attachment_folder ON attachment(folder, last_used);
-- Clean-up picks the least recently used unpinned notes first.
CREATE INDEX IF NOT EXISTS attachment_age ON attachment(pinned, last_used, id);

CREATE VIRTUAL TABLE IF NOT EXISTS note_fts USING fts5(
  title, showed, details, why, outcome,
  content='attachment', content_rowid='id', tokenize='unicode61'
);
CREATE TRIGGER IF NOT EXISTS attachment_ai AFTER INSERT ON attachment BEGIN
  INSERT INTO note_fts(rowid, title, showed, details, why, outcome)
  VALUES (new.id, new.title, new.showed, new.details, new.why, new.outcome);
END;
CREATE TRIGGER IF NOT EXISTS attachment_ad AFTER DELETE ON attachment BEGIN
  INSERT INTO note_fts(note_fts, rowid, title, showed, details, why, outcome)
  VALUES ('delete', old.id, old.title, old.showed, old.details, old.why, old.outcome);
END;
CREATE TRIGGER IF NOT EXISTS attachment_au AFTER UPDATE OF title, showed, details, why, outcome ON attachment BEGIN
  INSERT INTO note_fts(note_fts, rowid, title, showed, details, why, outcome)
  VALUES ('delete', old.id, old.title, old.showed, old.details, old.why, old.outcome);
  INSERT INTO note_fts(rowid, title, showed, details, why, outcome)
  VALUES (new.id, new.title, new.showed, new.details, new.why, new.outcome);
END;

CREATE TABLE IF NOT EXISTS sighting (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  attachment_id INTEGER NOT NULL REFERENCES attachment(id) ON DELETE CASCADE,
  session_id TEXT NOT NULL,
  tool TEXT NOT NULL,
  seen_at TEXT NOT NULL,
  message_time TEXT NOT NULL,
  position INTEGER NOT NULL,
  backlog INTEGER NOT NULL DEFAULT 0,
  UNIQUE(attachment_id, message_time, position)
);

CREATE TABLE IF NOT EXISTS session (
  session_id TEXT PRIMARY KEY,
  tool TEXT NOT NULL,
  scan_offset INTEGER NOT NULL DEFAULT 0,
  replies INTEGER NOT NULL DEFAULT 0,
  index_folder TEXT NOT NULL DEFAULT '',
  turn_started TEXT NOT NULL DEFAULT '',
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS session_item (
  session_id TEXT NOT NULL,
  attachment_id INTEGER NOT NULL REFERENCES attachment(id) ON DELETE CASCADE,
  touched_reply INTEGER NOT NULL DEFAULT -1,
  asked_reply INTEGER NOT NULL DEFAULT -1,
  reseen INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(session_id, attachment_id)
);

CREATE TABLE IF NOT EXISTS event (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  kind TEXT NOT NULL,
  session_id TEXT NOT NULL DEFAULT '',
  attachment_id INTEGER,
  info TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS event_kind ON event(kind, at);
-- Deleting a note removes its history and session links; without these,
-- each deletion reads the whole table.
CREATE INDEX IF NOT EXISTS event_attachment ON event(attachment_id);
CREATE INDEX IF NOT EXISTS session_item_attachment ON session_item(attachment_id);

CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);

-- Decisions the user and the assistant agreed about a project. They never
-- expire; a changed decision is marked replaced and points to its successor.
CREATE TABLE IF NOT EXISTS decision (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  folder TEXT NOT NULL,
  title TEXT NOT NULL,
  details TEXT NOT NULL DEFAULT '',
  why TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  replaced_by INTEGER,
  session TEXT NOT NULL DEFAULT '',
  tool TEXT NOT NULL DEFAULT '',
  created TEXT NOT NULL,
  updated TEXT NOT NULL,
  secrets_removed INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS decision_folder ON decision(folder, updated);
`

// Open opens the store, creating it on first use.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + path +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(1)&_pragma=secure_delete(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Two programs often open a brand-new store at the same moment: the step
	// that runs when a session starts, and the note tools. The very first
	// opening switches the file's mode, and SQLite refuses the second program
	// there at once instead of making it wait, so the waiting is done here.
	_, err = db.Exec(schema)
	for tries := 0; tries < 100 && err != nil && strings.Contains(err.Error(), "SQLITE_BUSY"); tries++ {
		time.Sleep(30 * time.Millisecond)
		_, err = db.Exec(schema)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("preparing the store: %w", err)
	}
	// Stores made before 0.3.3 lack this column; on others it changes nothing.
	_, _ = db.Exec(`ALTER TABLE session ADD COLUMN turn_started TEXT NOT NULL DEFAULT ''`)
	_ = os.Chmod(path, 0o600)
	return &Store{db: db, Now: time.Now}, nil
}

// Close releases the file.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) stamp() string { return s.Now().UTC().Format(time.RFC3339) }

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339, v)
	return t
}

func parseTimePtr(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := parseTime(v.String)
	return &t
}

func (s *Store) event(tx execer, kind, session string, attachment int64, info string) {
	var att any
	if attachment > 0 {
		att = attachment
	}
	_, _ = tx.Exec(`INSERT INTO event(at, kind, session_id, attachment_id, info) VALUES (?,?,?,?,?)`,
		s.stamp(), kind, session, att, info)
}

// Event records something that happened, for the numbers.
func (s *Store) Event(kind, session string, attachment int64, info string) {
	s.event(s.db, kind, session, attachment, info)
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// ---------------------------------------------------------------- sessions

// GetSession returns the session, creating it the first time it is seen.
func (s *Store) GetSession(id, tool string) (Session, bool, error) {
	now := s.stamp()
	res, err := s.db.Exec(`INSERT OR IGNORE INTO session(session_id, tool, first_seen, last_seen) VALUES (?,?,?,?)`,
		id, tool, now, now)
	if err != nil {
		return Session{}, false, err
	}
	created, _ := res.RowsAffected()
	if created == 0 {
		_, _ = s.db.Exec(`UPDATE session SET last_seen=? WHERE session_id=?`, now, id)
	}
	var sess Session
	var first, turn string
	err = s.db.QueryRow(`SELECT session_id, tool, scan_offset, replies, index_folder, first_seen, turn_started FROM session WHERE session_id=?`, id).
		Scan(&sess.ID, &sess.Tool, &sess.ScanOffset, &sess.Replies, &sess.IndexFolder, &first, &turn)
	sess.FirstSeen = parseTime(first)
	if turn != "" {
		sess.TurnStarted = parseTime(turn)
	}
	return sess, created > 0, err
}

// StartTurn remembers when the user's latest message began.
func (s *Store) StartTurn(id string) error {
	_, err := s.db.Exec(`UPDATE session SET turn_started=? WHERE session_id=?`, s.stamp(), id)
	return err
}

// DropPending stops asking about attachments that still have no note from
// before a session was closed or left. They are kept for the record only.
func (s *Store) DropPending(id string) error {
	_, err := s.db.Exec(`UPDATE attachment SET backlog=1 WHERE note_created IS NULL AND id IN
		(SELECT attachment_id FROM session_item WHERE session_id=?)`, id)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM session_item WHERE session_id=? AND attachment_id IN
		(SELECT id FROM attachment WHERE note_created IS NULL)`, id)
	return err
}

// SetScanOffset remembers how far the session record has been read.
func (s *Store) SetScanOffset(id string, offset int64) error {
	_, err := s.db.Exec(`UPDATE session SET scan_offset=? WHERE session_id=?`, offset, id)
	return err
}

// AddReply counts one finished reply and returns the new total.
func (s *Store) AddReply(id string) (int, error) {
	if _, err := s.db.Exec(`UPDATE session SET replies=replies+1 WHERE session_id=?`, id); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRow(`SELECT replies FROM session WHERE session_id=?`, id).Scan(&n)
	return n, err
}

// SetIndexFolder remembers which folder's list the session was last given.
func (s *Store) SetIndexFolder(id, folder string) error {
	_, err := s.db.Exec(`UPDATE session SET index_folder=? WHERE session_id=?`, folder, id)
	return err
}

// SessionFolder is the project a session works in, or "" if it is not known.
func (s *Store) SessionFolder(id string) string {
	var folder string
	_ = s.db.QueryRow(`SELECT index_folder FROM session WHERE session_id=?`, id).Scan(&folder)
	return folder
}

// ---------------------------------------------------------------- spotting

// RecordSighting registers that an attachment was seen in a session.
// It returns the item and whether this sighting is new. Backlog sightings
// are attachments that were already in a session before we started
// watching it: they are kept for the record but never asked about.
func (s *Store) RecordSighting(sp Spotted, folder, session, tool string, backlog bool) (Item, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Item{}, false, err
	}
	defer tx.Rollback()
	now := s.stamp()

	var id int64
	var hadNote bool
	var noteSession string
	var created sql.NullString
	err = tx.QueryRow(`SELECT id, note_created, note_session FROM attachment WHERE fingerprint=? AND folder=?`,
		sp.Fingerprint, folder).Scan(&id, &created, &noteSession)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.Exec(`INSERT INTO attachment
			(fingerprint, folder, kind, media_type, name, url, bytes, width, height, first_seen, last_seen, last_used, backlog)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			sp.Fingerprint, folder, sp.Kind, sp.MediaType, sp.Name, sp.URL, sp.Bytes, sp.Width, sp.Height,
			now, now, now, boolInt(backlog))
		if err != nil {
			return Item{}, false, err
		}
		id, _ = res.LastInsertId()
	case err != nil:
		return Item{}, false, err
	default:
		hadNote = created.Valid
	}

	res, err := tx.Exec(`INSERT OR IGNORE INTO sighting(attachment_id, session_id, tool, seen_at, message_time, position, backlog)
		VALUES (?,?,?,?,?,?,?)`, id, session, tool, now, sp.MessageTime, sp.Position, boolInt(backlog))
	if err != nil {
		return Item{}, false, err
	}
	fresh, _ := res.RowsAffected()
	if fresh > 0 {
		if _, err := tx.Exec(`UPDATE attachment SET times_seen=times_seen+1, last_seen=? WHERE id=?`, now, id); err != nil {
			return Item{}, false, err
		}
		if !backlog {
			reseen := hadNote && noteSession != session
			if _, err := tx.Exec(`UPDATE attachment SET backlog=0, last_used=? WHERE id=?`, now, id); err != nil {
				return Item{}, false, err
			}
			if _, err := tx.Exec(`INSERT INTO session_item(session_id, attachment_id, reseen) VALUES (?,?,?)
				ON CONFLICT(session_id, attachment_id) DO NOTHING`, session, id, boolInt(reseen)); err != nil {
				return Item{}, false, err
			}
			kind := "spotted"
			if hadNote {
				kind = "seen_again"
			}
			s.event(tx, kind, session, id, sp.Kind)
		}
	}
	if err := tx.Commit(); err != nil {
		return Item{}, false, err
	}
	item, err := s.Get(id)
	return item, fresh > 0, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Ask is one thing the assistant is asked to do at the end of a reply.
type Ask struct {
	Item        Item
	Reason      string // "new", "again" or "refresh"
	MessageTime string
	Position    int
	InMessage   int // how many attachments were in the same message
}

// Pending works out what to ask the assistant for at the end of a reply.
// It also marks as missed any attachment that has used up its tries.
func (s *Store) Pending(session string, replies int, refresh bool, refreshEvery int) ([]Ask, error) {
	missed, err := s.db.Query(`SELECT a.id FROM attachment a JOIN session_item si ON si.attachment_id=a.id
		WHERE si.session_id=? AND a.note_created IS NULL AND a.missed=0 AND a.tries>=?`, session, MaxTries)
	if err != nil {
		return nil, err
	}
	var missedIDs []int64
	for missed.Next() {
		var id int64
		_ = missed.Scan(&id)
		missedIDs = append(missedIDs, id)
	}
	missed.Close()
	for _, id := range missedIDs {
		_, _ = s.db.Exec(`UPDATE attachment SET missed=1 WHERE id=?`, id)
		s.Event("missed", session, id, "")
	}

	rows, err := s.db.Query(`SELECT si.attachment_id, si.touched_reply, si.asked_reply, si.reseen,
		a.note_created IS NOT NULL, a.tries, a.missed
		FROM session_item si JOIN attachment a ON a.id=si.attachment_id
		WHERE si.session_id=? ORDER BY si.attachment_id`, session)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id     int64
		reason string
	}
	var cands []cand
	for rows.Next() {
		var id int64
		var touched, asked, tries int
		var reseen, hasNote, isMissed bool
		if err := rows.Scan(&id, &touched, &asked, &reseen, &hasNote, &tries, &isMissed); err != nil {
			rows.Close()
			return nil, err
		}
		switch {
		case !hasNote:
			if !isMissed && tries < MaxTries {
				cands = append(cands, cand{id, "new"})
			}
		case reseen:
			if asked < 0 {
				cands = append(cands, cand{id, "again"})
			}
		case refresh && touched >= 0:
			due := replies-touched >= refreshEvery
			notNagging := asked <= touched || replies-asked >= 3*refreshEvery
			if due && notNagging {
				cands = append(cands, cand{id, "refresh"})
			}
		}
	}
	rows.Close()

	var asks []Ask
	for _, c := range cands {
		item, err := s.Get(c.id)
		if err != nil {
			continue
		}
		ask := Ask{Item: item, Reason: c.reason}
		_ = s.db.QueryRow(`SELECT message_time, position FROM sighting WHERE attachment_id=? AND session_id=?
			ORDER BY id DESC LIMIT 1`, c.id, session).Scan(&ask.MessageTime, &ask.Position)
		if ask.MessageTime != "" {
			_ = s.db.QueryRow(`SELECT COUNT(*) FROM sighting WHERE session_id=? AND message_time=?`,
				session, ask.MessageTime).Scan(&ask.InMessage)
		}
		asks = append(asks, ask)
	}
	return asks, nil
}

// MarkAsked records that the assistant was asked about these attachments.
func (s *Store) MarkAsked(session string, replies int, asks []Ask) {
	for _, a := range asks {
		_, _ = s.db.Exec(`UPDATE session_item SET asked_reply=? WHERE session_id=? AND attachment_id=?`,
			replies, session, a.Item.ID)
		if a.Reason == "new" {
			_, _ = s.db.Exec(`UPDATE attachment SET tries=tries+1 WHERE id=?`, a.Item.ID)
		}
		s.Event("asked", session, a.Item.ID, a.Reason)
	}
}

// ---------------------------------------------------------------- notes

const itemColumns = `id, fingerprint, folder, kind, media_type, name, url, bytes, width, height,
	first_seen, last_seen, times_seen, tries, missed, backlog,
	title, showed, details, why, outcome, note_session, note_tool,
	note_created, note_updated, last_used, pinned, secrets_removed, updates`

type scanner interface{ Scan(dest ...any) error }

func scanItem(row scanner) (Item, error) {
	var it Item
	var first, last, used string
	var created, updated sql.NullString
	err := row.Scan(&it.ID, &it.Fingerprint, &it.Folder, &it.Kind, &it.MediaType, &it.Name, &it.URL,
		&it.Bytes, &it.Width, &it.Height, &first, &last, &it.TimesSeen, &it.Tries, &it.Missed, &it.Backlog,
		&it.Title, &it.Showed, &it.Details, &it.Why, &it.Outcome, &it.NoteSession, &it.NoteTool,
		&created, &updated, &used, &it.Pinned, &it.SecretsRemoved, &it.Updates)
	if err != nil {
		return it, err
	}
	it.FirstSeen, it.LastSeen, it.LastUsed = parseTime(first), parseTime(last), parseTime(used)
	it.NoteCreated, it.NoteUpdated = parseTimePtr(created), parseTimePtr(updated)
	return it, nil
}

// Get returns one item without counting it as used.
func (s *Store) Get(id int64) (Item, error) {
	it, err := scanItem(s.db.QueryRow(`SELECT `+itemColumns+` FROM attachment WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	return it, err
}

// Open returns one item and counts it as used, which keeps it from expiring.
func (s *Store) Open(id int64, by string) (Item, error) {
	it, err := s.Get(id)
	if err != nil {
		return it, err
	}
	_, _ = s.db.Exec(`UPDATE attachment SET last_used=? WHERE id=?`, s.stamp(), id)
	s.Event("opened", "", id, by)
	return it, nil
}

func clip(text string, max int) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max-1]) + "…"
}

// SaveNote writes or updates the note for an attachment. Secrets are
// removed from every field first. It returns the item and whether the note
// is new.
func (s *Store) SaveNote(id int64, f Fields, tool string) (Item, bool, error) {
	cur, err := s.Get(id)
	if err != nil {
		return cur, false, err
	}
	removed := 0
	clean := func(text string, max int) string {
		out, n := secrets.Scrub(clip(text, max))
		removed += n
		return out
	}
	pick := func(next, old string, max int) string {
		if strings.TrimSpace(next) == "" {
			return old
		}
		return clean(next, max)
	}
	title := pick(f.Title, cur.Title, maxTitle)
	showed := pick(f.Showed, cur.Showed, maxField)
	details := pick(f.Details, cur.Details, maxField)
	why := pick(f.Why, cur.Why, maxField)
	outcome := pick(f.Outcome, cur.Outcome, maxField)
	if title == "" && showed == "" && details == "" {
		return cur, false, errors.New("a note needs at least a title, what it showed, or details")
	}

	// The session that most recently saw this attachment is the one writing.
	var session string
	var replies int
	_ = s.db.QueryRow(`SELECT se.session_id, se.replies FROM session_item si
		JOIN session se ON se.session_id=si.session_id
		WHERE si.attachment_id=? ORDER BY se.last_seen DESC LIMIT 1`, id).Scan(&session, &replies)

	now := s.stamp()
	isNew := !cur.HasNote()
	if isNew {
		_, err = s.db.Exec(`UPDATE attachment SET title=?, showed=?, details=?, why=?, outcome=?,
			note_session=?, note_tool=?, note_created=?, note_updated=?, last_used=?,
			secrets_removed=secrets_removed+?, missed=0, backlog=0 WHERE id=?`,
			title, showed, details, why, outcome, session, tool, now, now, now, removed, id)
	} else {
		_, err = s.db.Exec(`UPDATE attachment SET title=?, showed=?, details=?, why=?, outcome=?,
			note_updated=?, last_used=?, secrets_removed=secrets_removed+?, updates=updates+1 WHERE id=?`,
			title, showed, details, why, outcome, now, now, removed, id)
	}
	if err != nil {
		return cur, false, err
	}
	if session != "" {
		_, _ = s.db.Exec(`UPDATE session_item SET touched_reply=?, reseen=0 WHERE session_id=? AND attachment_id=?`,
			replies, session, id)
	}
	kind := "note_updated"
	info := ""
	if isNew {
		kind = "note_saved"
		info = fmt.Sprintf("%d", int(s.Now().Sub(cur.LastSeen).Seconds()))
	}
	s.Event(kind, session, id, info)
	if removed > 0 {
		s.Event("secret_removed", session, id, fmt.Sprintf("%d", removed))
	}
	item, err := s.Get(id)
	return item, isNew, err
}

// folderClause matches a folder and everything inside it. Both separators
// are accepted, since Windows paths may use either. Ranges are used rather
// than patterns so the folder index is used: everything inside "/p/a" sorts
// from "/p/a/" up to "/p/a0", as "0" follows "/" (and "]" follows "\").
func folderClause(folder string) (string, []any) {
	return `(folder = ? OR (folder >= ? AND folder < ?) OR (folder >= ? AND folder < ?))`,
		[]any{folder, folder + "/", folder + "0", folder + `\`, folder + "]"}
}

// List returns items, most recently used first. An empty folder means all.
func (s *Store) List(folder string, notesOnly bool, limit int) ([]Item, error) {
	where := []string{"1=1"}
	var args []any
	if folder != "" {
		clause, a := folderClause(folder)
		where = append(where, clause)
		args = append(args, a...)
	}
	if notesOnly {
		where = append(where, "note_created IS NOT NULL")
	}
	if limit <= 0 {
		limit = 1000
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT `+itemColumns+` FROM attachment WHERE `+strings.Join(where, " AND ")+
		` ORDER BY pinned DESC, last_used DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows)
}

func collect(rows *sql.Rows) ([]Item, error) {
	var items []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// Count returns how many notes a folder holds.
func (s *Store) Count(folder string) (int, error) {
	clause, args := folderClause(folder)
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM attachment WHERE note_created IS NOT NULL AND `+clause, args...).Scan(&n)
	return n, err
}

// MissedCount returns attachments in a folder that never got a note.
func (s *Store) MissedCount(folder string) (int, error) {
	clause, args := folderClause(folder)
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM attachment WHERE note_created IS NULL AND missed=1 AND `+clause, args...).Scan(&n)
	return n, err
}

// Search finds notes containing all the given words. An empty folder
// searches every project.
func (s *Store) Search(query, folder string, limit int) ([]Item, error) {
	var terms []string
	for _, word := range strings.Fields(query) {
		word = strings.Trim(word, `"'`)
		word = strings.ReplaceAll(word, `"`, "")
		if word != "" {
			terms = append(terms, `"`+word+`"*`)
		}
	}
	if len(terms) == 0 {
		return s.List(folder, true, limit)
	}
	if limit <= 0 {
		limit = 20
	}
	where := `note_fts MATCH ? AND a.note_created IS NOT NULL`
	args := []any{strings.Join(terms, " ")}
	if folder != "" {
		clause, a := folderClause(folder)
		where += " AND " + strings.ReplaceAll(clause, "folder", "a.folder")
		args = append(args, a...)
	}
	args = append(args, limit)
	cols := "a." + strings.ReplaceAll(strings.Join(strings.Fields(itemColumns), " "), ", ", ", a.")
	rows, err := s.db.Query(`SELECT `+cols+` FROM note_fts JOIN attachment a ON a.id = note_fts.rowid
		WHERE `+where+` ORDER BY bm25(note_fts) LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows)
}

// Pin keeps a note from expiring, or lets it expire again.
func (s *Store) Pin(id int64, pinned bool) error {
	res, err := s.db.Exec(`UPDATE attachment SET pinned=? WHERE id=?`, boolInt(pinned), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a note together with its fingerprint and its history.
func (s *Store) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM attachment WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, _ = s.db.Exec(`DELETE FROM event WHERE attachment_id=?`, id)
	return nil
}

// DeleteFolder removes everything filed under a folder. An empty folder
// removes everything.
func (s *Store) DeleteFolder(folder string) (int, error) {
	items, err := s.List(folder, false, 1000000)
	if err != nil {
		return 0, err
	}
	for _, it := range items {
		if err := s.Delete(it.ID); err != nil && !errors.Is(err, ErrNotFound) {
			return 0, err
		}
	}
	if folder == "" {
		_, _ = s.db.Exec(`DELETE FROM decision`)
	} else {
		clause, params := folderClause(folder)
		_, _ = s.db.Exec(`DELETE FROM decision WHERE `+clause, params...)
	}
	if folder == "" {
		_, _ = s.db.Exec(`DELETE FROM event`)
		_, _ = s.db.Exec(`DELETE FROM session`)
		_, _ = s.db.Exec(`DELETE FROM session_item`)
	}
	_, _ = s.db.Exec(`VACUUM`)
	return len(items), nil
}

// ---------------------------------------------------------------- lifetime

// SizeBytes is the space the store's contents take.
func (s *Store) SizeBytes() int64 {
	var pages, free, size int64
	_ = s.db.QueryRow(`PRAGMA page_count`).Scan(&pages)
	_ = s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	_ = s.db.QueryRow(`PRAGMA page_size`).Scan(&size)
	return (pages - free) * size
}

// Clean-up runs when a session starts, so it must never hold one up for
// long. A large backlog (after a long break, or a lowered limit) is worked
// off over several starts instead: each run stops after CleanupBudget, or
// after CleanupLimit notes, whichever comes first.
var (
	CleanupBudget = 300 * time.Millisecond
	CleanupLimit  = 100000
)

// cleanupBatch is how many notes are removed in one transaction.
const cleanupBatch = 100

// Cleanup deletes notes unused for expireDays, then the least recently
// used ones until the store fits under maxMB. Pinned notes always stay. It
// reports how many notes it removed and whether it finished; when it did
// not, the rest is left for the next run.
func (s *Store) Cleanup(expireDays, maxMB int) (removed int, finished bool, err error) {
	began := time.Now()
	room := func() bool { return removed < CleanupLimit && time.Since(began) < CleanupBudget }
	cutoff := s.Now().UTC().AddDate(0, 0, -expireDays).Format(time.RFC3339)
	for {
		if !room() {
			return removed, false, nil
		}
		n, err := s.removeOldest(min(cleanupBatch, CleanupLimit-removed), "age", cutoff)
		removed += n
		if err != nil {
			return removed, false, err
		}
		if n == 0 {
			break
		}
	}

	limit := int64(maxMB) * 1024 * 1024
	for s.SizeBytes() > limit {
		if !room() {
			return removed, false, nil
		}
		// Small steps, because the space a note takes is only known after it
		// is gone.
		n, err := s.removeOldest(min(50, CleanupLimit-removed), "size", "")
		removed += n
		if err != nil {
			return removed, false, err
		}
		if n == 0 {
			break // only pinned notes are left
		}
	}

	// Housekeeping that holds no note text.
	old := s.Now().UTC().AddDate(0, 0, -2*expireDays).Format(time.RFC3339)
	_, _ = s.db.Exec(`DELETE FROM event WHERE at < ?`, old)
	_, _ = s.db.Exec(`DELETE FROM session WHERE last_seen < ?`, old)
	_, _ = s.db.Exec(`DELETE FROM session_item WHERE session_id NOT IN (SELECT session_id FROM session)`)
	return removed, true, nil
}

// removeOldest deletes up to n of the least recently used unpinned notes in
// one transaction, each with its history, and records why they went. With a
// cutoff, only notes last used before it are removed.
func (s *Store) removeOldest(n int, why, cutoff string) (int, error) {
	query := `SELECT id FROM attachment WHERE pinned=0`
	args := []any{}
	if cutoff != "" {
		query += ` AND last_used < ?`
		args = append(args, cutoff)
	}
	query += ` ORDER BY last_used ASC, id ASC LIMIT ?`
	args = append(args, n)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return 0, err
	}
	var ids []any
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, nil
	}
	in := "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")"
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM event WHERE attachment_id IN `+in, ids...); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM attachment WHERE id IN `+in, ids...); err != nil {
		return 0, err
	}
	for range ids {
		s.event(tx, "expired", "", 0, why)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// Meta reads a small stored value.
func (s *Store) Meta(key string) string {
	var v string
	_ = s.db.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	return v
}

// SetMeta writes a small stored value.
func (s *Store) SetMeta(key, value string) {
	_, _ = s.db.Exec(`INSERT INTO meta(key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
}

// ---------------------------------------------------------------- numbers

// Stats are the numbers shown to the user.
type Stats struct {
	Spotted        int // attachments seen since we started watching
	Noted          int // of those, how many have a note
	Missed         int // gave up after the allowed tries
	Waiting        int // seen, no note yet, still being asked
	Backlog        int // already in a session before we started watching
	Updated        int // notes whose outcome was updated after arrival
	Recalled       int // notes opened again later
	SecretsRemoved int
	Expired        int
	Pinned         int
	MedianSeconds  int // paste to note
	SizeBytes      int64
}

// CaptureRate is noted ÷ spotted, as a percentage. It is -1 with no data.
func (st Stats) CaptureRate() float64 {
	if st.Spotted == 0 {
		return -1
	}
	return 100 * float64(st.Noted) / float64(st.Spotted)
}

// Stats counts everything. An empty folder means all projects.
func (s *Store) Stats(folder string) (Stats, error) {
	var st Stats
	clause, args := "1=1", []any{}
	if folder != "" {
		clause, args = folderClause(folder)
	}
	one := func(dest *int, cond string) {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM attachment WHERE `+clause+` AND `+cond, args...).Scan(dest)
	}
	one(&st.Spotted, `backlog=0`)
	one(&st.Noted, `backlog=0 AND note_created IS NOT NULL`)
	one(&st.Missed, `backlog=0 AND note_created IS NULL AND missed=1`)
	one(&st.Waiting, `backlog=0 AND note_created IS NULL AND missed=0`)
	one(&st.Backlog, `backlog=1`)
	one(&st.Updated, `updates>0`)
	one(&st.Pinned, `pinned=1`)
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(secrets_removed),0) FROM attachment WHERE `+clause, args...).Scan(&st.SecretsRemoved)
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT attachment_id) FROM event WHERE kind='opened'
		AND attachment_id IN (SELECT id FROM attachment WHERE `+clause+`)`, args...).Scan(&st.Recalled)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM event WHERE kind='expired'`).Scan(&st.Expired)

	rows, err := s.db.Query(`SELECT CAST(info AS INTEGER) FROM event WHERE kind='note_saved' AND info<>''
		AND attachment_id IN (SELECT id FROM attachment WHERE `+clause+`) ORDER BY 1`, args...)
	if err == nil {
		var secs []int
		for rows.Next() {
			var v int
			_ = rows.Scan(&v)
			secs = append(secs, v)
		}
		rows.Close()
		if len(secs) > 0 {
			st.MedianSeconds = secs[len(secs)/2]
		}
	}
	st.SizeBytes = s.SizeBytes()
	return st, nil
}

// Events returns recent events of one kind, newest first. Used by tests
// and the health check.
func (s *Store) Events(kind string, limit int) ([]string, error) {
	rows, err := s.db.Query(`SELECT info FROM event WHERE kind=? ORDER BY id DESC LIMIT ?`, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var info string
		_ = rows.Scan(&info)
		out = append(out, info)
	}
	return out, rows.Err()
}

// SessionHasNotes reports whether a session wrote or revisited any note.
func (s *Store) SessionHasNotes(session string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM session_item si JOIN attachment a ON a.id=si.attachment_id
		WHERE si.session_id=? AND a.note_created IS NOT NULL`, session).Scan(&n)
	return n > 0
}
