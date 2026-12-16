// Package spotter finds the attachments a user shared, by reading the
// session record an AI tool keeps on disk. It never keeps the attachment
// itself: only a fingerprint, type and size.
package spotter

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	_ "image/gif"  // read picture sizes
	_ "image/jpeg" // read picture sizes
	_ "image/png"  // read picture sizes
	"io"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"attachment-memory/internal/store"

	_ "golang.org/x/image/webp" // read picture sizes
)

// maxHashFile is the largest referenced file we will read to fingerprint.
const maxHashFile = 64 << 20

type ccLine struct {
	Type             string `json:"type"`
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	Timestamp        string `json:"timestamp"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment *struct {
		Type     string `json:"type"`
		Filename string `json:"filename"`
		FileSize int64  `json:"fileSize"`
		Content  struct {
			Type string `json:"type"` // text, pdf, image, ...
			File struct {
				OriginalSize int64 `json:"originalSize"`
			} `json:"file"`
		} `json:"content"`
	} `json:"attachment"`
}

type ccBlock struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
		URL       string `json:"url"`
		FileID    string `json:"file_id"`
	} `json:"source"`
}

// ScanClaudeCode reads a Claude Code session record from offset and returns
// the attachments the user shared in the new part, with the offset to
// resume from next time. A half-written last line is left for next time.
// Screenshots the assistant took itself are tool results and are skipped.
func ScanClaudeCode(path string, offset int64) ([]store.Spotted, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, offset, err
	}
	if offset > info.Size() {
		offset = 0 // the record was rewritten; start again
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}

	var found []store.Spotted
	typed := "" // the user's latest message, to tell files they named from the rest
	if offset > 0 {
		typed = typedBefore(file, offset)
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return nil, offset, err
		}
	}
	reader := bufio.NewReaderSize(file, 1<<20)
	for {
		raw, err := reader.ReadBytes('\n')
		if len(raw) == 0 || raw[len(raw)-1] != '\n' {
			break // end of file, or a line still being written
		}
		offset += int64(len(raw))
		if text, ok := typedText(raw); ok {
			typed = text
		}
		if interesting(raw) {
			attached := bytes.Contains(raw, []byte(`"type":"attachment"`))
			for _, sp := range parseClaudeCodeLine(raw) {
				if attached && !namedIn(typed, sp.Name) {
					continue
				}
				found = append(found, sp)
			}
		}
		if err != nil {
			break
		}
	}
	return found, offset, nil
}

// namedIn says whether the user named a file with "@" in their message.
// Claude Code also attaches files by itself, for example the ones it was
// working on when a long session is shortened. Those were not shared.
func namedIn(typed, name string) bool {
	return strings.Contains(typed, "@") && strings.Contains(typed, name)
}

// typedText returns what the user typed, if the line is a message of theirs.
// The summary of a shortened session counts as an empty message, so that
// nothing attached after it is taken for something named before it.
func typedText(raw []byte) (string, bool) {
	if !bytes.Contains(raw, []byte(`"type":"user"`)) {
		return "", false
	}
	var line ccLine
	if json.Unmarshal(raw, &line) != nil || line.Type != "user" || line.IsSidechain {
		return "", false
	}
	if line.IsCompactSummary {
		return "", true
	}
	var text string
	if json.Unmarshal(line.Message.Content, &text) == nil {
		return text, true
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(line.Message.Content, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// typedBefore finds the user's latest message just before offset, for when a
// message and the files named in it are read in two goes.
func typedBefore(file io.ReaderAt, offset int64) string {
	const window = 1 << 20
	start := max(0, offset-window)
	chunk := make([]byte, offset-start)
	if _, err := file.ReadAt(chunk, start); err != nil {
		return ""
	}
	lines := bytes.Split(chunk, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if text, ok := typedText(lines[i]); ok {
			return text
		}
	}
	return ""
}

func interesting(raw []byte) bool {
	return bytes.Contains(raw, []byte(`"image"`)) ||
		bytes.Contains(raw, []byte(`"document"`)) ||
		bytes.Contains(raw, []byte(`"pdf_reference"`)) ||
		(bytes.Contains(raw, []byte(`"type":"attachment"`)) && bytes.Contains(raw, []byte(`"type":"file"`)))
}

// fileShared turns a file the user named in a message (for example
// "@~/Downloads/report.pdf") into an attachment. Path is set so the caller
// can skip files that live inside the project, which stay on disk anyway.
func fileShared(path, contentType string, size int64, when string) store.Spotted {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		size = info.Size()
	}
	sp := store.Spotted{
		Kind:        "file",
		MediaType:   mime.TypeByExtension(strings.ToLower(filepath.Ext(path))),
		Fingerprint: fileFingerprint(path, size),
		Name:        filepath.Base(path),
		Path:        path,
		Bytes:       size,
		MessageTime: when,
		Position:    1,
	}
	if i := strings.Index(sp.MediaType, ";"); i >= 0 {
		sp.MediaType = sp.MediaType[:i]
	}
	switch contentType {
	case "pdf":
		sp.Kind, sp.MediaType = "document", "application/pdf"
	case "image":
		sp.Kind = "picture"
	}
	return sp
}

func parseClaudeCodeLine(raw []byte) []store.Spotted {
	var line ccLine
	if json.Unmarshal(raw, &line) != nil || line.IsSidechain || line.IsCompactSummary {
		return nil
	}

	if line.Type == "attachment" && line.Attachment != nil && line.Attachment.Type == "pdf_reference" {
		name := line.Attachment.Filename
		return []store.Spotted{{
			Kind:        "document",
			MediaType:   "application/pdf",
			Fingerprint: fileFingerprint(name, line.Attachment.FileSize),
			Name:        filepath.Base(name),
			Bytes:       line.Attachment.FileSize,
			MessageTime: line.Timestamp,
			Position:    1,
		}}
	}

	if line.Type == "attachment" && line.Attachment != nil && line.Attachment.Type == "file" && line.Attachment.Filename != "" {
		a := line.Attachment
		return []store.Spotted{fileShared(a.Filename, a.Content.Type, a.Content.File.OriginalSize, line.Timestamp)}
	}

	if line.Type != "user" {
		return nil
	}
	var blocks []ccBlock
	if json.Unmarshal(line.Message.Content, &blocks) != nil {
		return nil // plain-text message
	}
	var found []store.Spotted
	position := 0
	for _, block := range blocks {
		if block.Type != "image" && block.Type != "document" {
			continue // includes tool results, which hold the assistant's own screenshots
		}
		position++
		sp := store.Spotted{
			Kind:        "picture",
			MediaType:   block.Source.MediaType,
			Name:        block.Title,
			MessageTime: line.Timestamp,
			Position:    position,
		}
		if block.Type == "document" {
			sp.Kind = "document"
		}
		switch {
		case block.Source.Data != "":
			data, err := base64.StdEncoding.DecodeString(block.Source.Data)
			if err != nil {
				data = []byte(block.Source.Data)
			}
			sp.Fingerprint = hashBytes(data)
			sp.Bytes = int64(len(data))
			if sp.Kind == "picture" {
				if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
					sp.Width, sp.Height = cfg.Width, cfg.Height
				}
			}
		case block.Source.URL != "":
			sp.URL = block.Source.URL
			sp.Fingerprint = hashBytes([]byte("url:" + block.Source.URL))
		case block.Source.FileID != "":
			sp.Fingerprint = hashBytes([]byte("file:" + block.Source.FileID))
		default:
			continue
		}
		found = append(found, sp)
	}
	return found
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// fileFingerprint hashes a referenced file's contents when it can be read,
// and falls back to its name and size when it cannot.
func fileFingerprint(path string, size int64) string {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= maxHashFile {
		if file, err := os.Open(path); err == nil {
			defer file.Close()
			hash := sha256.New()
			if _, err := io.Copy(hash, file); err == nil {
				return hex.EncodeToString(hash.Sum(nil))
			}
		}
	}
	return hashBytes([]byte("ref:" + strings.ToLower(filepath.Base(path)) + ":" + strconv.FormatInt(size, 10)))
}
