package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"attachment-memory/internal/secrets"
)

// Decision statuses. Replaced is set only by saving a newer decision.
const (
	Agreed    = "agreed"
	RuledOut  = "ruled out"
	OpenIssue = "open"
	Replaced  = "replaced"
)

// ErrNoDecision is returned for an id that names no decision.
var ErrNoDecision = errors.New("no decision with that id")

// Decision is something the user and the assistant settled about a project
// that the code alone does not show.
type Decision struct {
	ID             int64
	Folder         string
	Title          string
	Details        string
	Why            string
	Status         string
	ReplacedBy     int64
	Session        string
	Tool           string
	Created        time.Time
	Updated        time.Time
	SecretsRemoved int
}

// Label is the decision's id as people see it, like D-0007.
func (d Decision) Label() string { return DecisionLabel(d.ID) }

// DecisionLabel formats a decision id.
func DecisionLabel(id int64) string { return fmt.Sprintf("D-%04d", id) }

// ParseDecisionLabel reads "D-0007", "d7" or "7".
func ParseDecisionLabel(s string) (int64, error) {
	t := strings.TrimSpace(strings.ToUpper(s))
	t = strings.TrimPrefix(strings.TrimPrefix(t, "D-"), "D")
	id, err := strconv.ParseInt(t, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not a decision id (they look like D-0007)", s)
	}
	return id, nil
}

// DecisionFields is what the assistant writes. Replaces names an earlier
// decision this one changes; ID, when set, updates that decision instead of
// adding one.
type DecisionFields struct {
	ID       int64
	Title    string
	Details  string
	Why      string
	Status   string
	Replaces int64
}

// NormalStatus maps the words an assistant may use to a status, or "".
func NormalStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(s))) {
	case "", "agreed", "decided", "accepted":
		return Agreed
	case "ruled out", "rejected", "dropped":
		return RuledOut
	case "open", "parked", "pending":
		return OpenIssue
	}
	return ""
}

const decisionColumns = `id, folder, title, details, why, status, COALESCE(replaced_by, 0),
	session, tool, created, updated, secrets_removed`

func scanDecision(row scanner) (Decision, error) {
	var d Decision
	var created, updated string
	err := row.Scan(&d.ID, &d.Folder, &d.Title, &d.Details, &d.Why, &d.Status, &d.ReplacedBy,
		&d.Session, &d.Tool, &created, &updated, &d.SecretsRemoved)
	d.Created, d.Updated = parseTime(created), parseTime(updated)
	return d, err
}

// GetDecision reads one decision.
func (s *Store) GetDecision(id int64) (Decision, error) {
	d, err := scanDecision(s.db.QueryRow(`SELECT `+decisionColumns+` FROM decision WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNoDecision
	}
	return d, err
}

// SaveDecision records a decision for a folder, or updates one. Secrets are
// removed from every field first. Saving a decision that replaces another
// marks the other replaced, in the same step.
func (s *Store) SaveDecision(f DecisionFields, folder, session, tool string) (Decision, bool, error) {
	status := NormalStatus(f.Status)
	if status == "" {
		return Decision{}, false, fmt.Errorf("status %q is not one of agreed, ruled out or open", f.Status)
	}
	removed := 0
	clean := func(text string, max int) string {
		out, n := secrets.Scrub(clip(strings.TrimSpace(text), max))
		removed += n
		return out
	}
	now := s.stamp()

	if f.ID > 0 {
		cur, err := s.GetDecision(f.ID)
		if err != nil {
			return cur, false, err
		}
		pick := func(next, old string, max int) string {
			if strings.TrimSpace(next) == "" {
				return old
			}
			return clean(next, max)
		}
		if cur.Status == Replaced {
			status = Replaced // only a newer decision undoes a replacement
		} else if strings.TrimSpace(f.Status) == "" {
			status = cur.Status
		}
		_, err = s.db.Exec(`UPDATE decision SET title=?, details=?, why=?, status=?, updated=?,
			secrets_removed=secrets_removed+? WHERE id=?`,
			pick(f.Title, cur.Title, maxTitle), pick(f.Details, cur.Details, maxField),
			pick(f.Why, cur.Why, maxField), status, now, removed, f.ID)
		if err != nil {
			return cur, false, err
		}
		s.Event("decision_updated", session, 0, DecisionLabel(f.ID))
		d, err := s.GetDecision(f.ID)
		return d, false, err
	}

	title := clean(f.Title, maxTitle)
	if title == "" {
		return Decision{}, false, errors.New("a decision needs a title: the decision in one line")
	}
	if folder == "" {
		return Decision{}, false, errors.New("the current project is not known here: pass folder with the project's full path")
	}
	var old Decision
	if f.Replaces > 0 {
		var err error
		if old, err = s.GetDecision(f.Replaces); err != nil {
			return old, false, err
		}
		if old.Folder != folder {
			return old, false, fmt.Errorf("%s belongs to another project", old.Label())
		}
	}
	details, why := clean(f.Details, maxField), clean(f.Why, maxField)

	tx, err := s.db.Begin()
	if err != nil {
		return Decision{}, false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO decision(folder, title, details, why, status, session, tool, created, updated, secrets_removed)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, folder, title, details, why, status, session, tool, now, now, removed)
	if err != nil {
		return Decision{}, false, err
	}
	id, _ := res.LastInsertId()
	if old.ID > 0 {
		if _, err := tx.Exec(`UPDATE decision SET status=?, replaced_by=?, updated=? WHERE id=?`,
			Replaced, id, now, old.ID); err != nil {
			return Decision{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Decision{}, false, err
	}
	s.Event("decision_saved", session, 0, DecisionLabel(id))
	d, err := s.GetDecision(id)
	return d, true, err
}

// Decisions lists a folder's decisions, newest first. Replaced ones are
// left out unless asked for. An empty folder means every folder; query, when
// set, keeps only decisions containing all its words.
func (s *Store) Decisions(folder, query string, withReplaced bool, limit int) ([]Decision, error) {
	where := []string{"1=1"}
	var params []any
	if folder != "" {
		clause, p := folderClause(folder)
		where = append(where, clause)
		params = append(params, p...)
	}
	if !withReplaced {
		where = append(where, "status <> ?")
		params = append(params, Replaced)
	}
	for _, word := range strings.Fields(query) {
		where = append(where, "(title || ' ' || details || ' ' || why) LIKE ? ESCAPE '\\'")
		params = append(params, "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(word)+"%")
	}
	if limit <= 0 {
		limit = 1000000
	}
	params = append(params, limit)
	rows, err := s.db.Query(`SELECT `+decisionColumns+` FROM decision WHERE `+strings.Join(where, " AND ")+
		` ORDER BY updated DESC, id DESC LIMIT ?`, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Decision
	for rows.Next() {
		d, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DecisionCount counts a folder's current decisions.
func (s *Store) DecisionCount(folder string) int {
	clause, params := folderClause(folder)
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM decision WHERE `+clause+` AND status <> ?`,
		append(params, Replaced)...).Scan(&n)
	return n
}

// DeleteDecision removes one decision. A decision it had replaced becomes
// current again.
func (s *Store) DeleteDecision(id int64) error {
	res, err := s.db.Exec(`DELETE FROM decision WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoDecision
	}
	_, _ = s.db.Exec(`UPDATE decision SET status=?, replaced_by=NULL WHERE replaced_by=?`, Agreed, id)
	return nil
}
