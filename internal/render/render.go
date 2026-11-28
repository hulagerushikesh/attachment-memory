// Package render turns notes into the text given to the assistant and
// shown to the user.
package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"attachment-memory/internal/store"
)

// maxIndexChars keeps the list well under the 10,000 characters an AI tool
// accepts from an add-on.
const maxIndexChars = 2000

// ShortFolder shows a folder relative to the home folder.
func ShortFolder(folder string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, folder); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + rel
		}
	}
	return folder
}

// Size formats a byte count for people.
func Size(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// What describes the attachment itself in a few words.
func What(it store.Item) string {
	parts := []string{it.Kind}
	if t := strings.TrimPrefix(it.MediaType, "image/"); t != "" && t != it.MediaType {
		parts = append(parts, strings.ToUpper(t))
	} else if it.MediaType == "application/pdf" {
		parts = append(parts, "PDF")
	}
	if it.Width > 0 && it.Height > 0 {
		parts = append(parts, fmt.Sprintf("%dx%d", it.Width, it.Height))
	}
	if s := Size(it.Bytes); s != "" {
		parts = append(parts, s)
	}
	if it.Name != "" && it.Kind != "link" && it.Kind != "video" {
		parts = append(parts, fmt.Sprintf("%q", it.Name))
	}
	if it.URL != "" {
		parts = append(parts, it.URL)
	}
	return strings.Join(parts, ", ")
}

func oneLine(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > max {
		return string(runes[:max-1]) + "…"
	}
	return text
}

// IndexLine is one note in the returning list.
func IndexLine(it store.Item) string {
	when := it.LastSeen
	if it.NoteUpdated != nil {
		when = *it.NoteUpdated
	}
	line := fmt.Sprintf("%s · %s · %s · %s", it.Label(), when.Local().Format("2 Jan"), it.Kind, oneLine(it.Title, 90))
	if it.Outcome != "" {
		line += " → " + oneLine(it.Outcome, 90)
	}
	if it.Pinned {
		line += " (pinned)"
	}
	return line
}

// Index is the short list of a folder's notes handed to the assistant when
// a session starts, is shortened, or moves folder. It returns "" when there
// is nothing to say.
func Index(folder string, items []store.Item, total, missed, maxLines int) string {
	if len(items) == 0 && missed == 0 {
		return ""
	}
	var b strings.Builder
	shown := 0
	var lines []string
	used := 0
	for _, it := range items {
		if shown >= maxLines {
			break
		}
		line := IndexLine(it)
		if used+len(line) > maxIndexChars {
			break
		}
		lines = append(lines, line)
		used += len(line) + 1
		shown++
	}
	if shown > 0 {
		fmt.Fprintf(&b, "Attachment notes for %s (%d of %d). These record screenshots, documents and links the user shared in earlier sessions, which you can no longer see.\n",
			ShortFolder(folder), shown, total)
		b.WriteString(strings.Join(lines, "\n"))
		b.WriteString("\nOpen a note in full with the note_get tool before relying on it. Find others with note_search (set all_projects to search every folder).")
	}
	if missed > 0 {
		if shown > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d earlier attachment(s) in this folder never got a note. Mention this only if the user asks about a missing attachment.", missed)
	}
	return b.String()
}

// Full is a whole note as text.
func Full(it store.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %s\n", it.Label(), firstNonEmpty(it.Title, "(no note yet)"))
	fmt.Fprintf(&b, "Attachment: %s\n", What(it))
	fmt.Fprintf(&b, "Folder: %s\n", ShortFolder(it.Folder))
	fmt.Fprintf(&b, "First seen: %s · seen %d time(s)", stamp(it.FirstSeen), it.TimesSeen)
	if it.NoteUpdated != nil {
		fmt.Fprintf(&b, " · note updated %s", stamp(*it.NoteUpdated))
	}
	if it.Pinned {
		b.WriteString(" · pinned")
	}
	b.WriteString("\n")
	section := func(name, text string) {
		if strings.TrimSpace(text) != "" {
			fmt.Fprintf(&b, "\n%s:\n%s\n", name, text)
		}
	}
	section("What it showed", it.Showed)
	section("Exact details", it.Details)
	section("Why it was shared", it.Why)
	section("What was decided or done", it.Outcome)
	if it.SecretsRemoved > 0 {
		fmt.Fprintf(&b, "\n(%d secret(s) were removed from this note when it was saved.)\n", it.SecretsRemoved)
	}
	fmt.Fprintf(&b, "\nFingerprint: %s\n", it.Fingerprint)
	return b.String()
}

func stamp(t time.Time) string { return t.Local().Format("2 Jan 2006 15:04") }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ClockTime formats an RFC 3339 time as a local clock time, or "".
func ClockTime(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, rfc)
		if err != nil {
			return ""
		}
	}
	return t.Local().Format("15:04")
}
