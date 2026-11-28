package spotter

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"io"
	"os"
	"strings"

	"attachment-memory/internal/store"
)

type cxLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			ImageURL string `json:"image_url"`
			Filename string `json:"filename"`
			FileData string `json:"file_data"`
			FileURL  string `json:"file_url"`
		} `json:"content"`
	} `json:"payload"`
}

// ScanCodex reads a Codex session record (a "rollout" file) from offset and
// returns what the user attached in the new part: pictures and files placed
// in their own messages. Pictures the assistant looked at with its own tools
// are not user messages and are skipped.
func ScanCodex(path string, offset int64) ([]store.Spotted, int64, error) {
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
		offset = 0
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}

	var found []store.Spotted
	reader := bufio.NewReaderSize(file, 1<<20)
	for {
		raw, err := reader.ReadBytes('\n')
		if len(raw) == 0 || raw[len(raw)-1] != '\n' {
			break
		}
		offset += int64(len(raw))
		if bytes.Contains(raw, []byte(`"role":"user"`)) &&
			(bytes.Contains(raw, []byte(`"input_image"`)) || bytes.Contains(raw, []byte(`"input_file"`))) {
			found = append(found, parseCodexLine(raw)...)
		}
		if err != nil {
			break
		}
	}
	return found, offset, nil
}

func parseCodexLine(raw []byte) []store.Spotted {
	var line cxLine
	if json.Unmarshal(raw, &line) != nil || line.Type != "response_item" ||
		line.Payload.Type != "message" || line.Payload.Role != "user" {
		return nil
	}
	var found []store.Spotted
	position := 0
	for _, c := range line.Payload.Content {
		switch c.Type {
		case "input_image":
			media, data, ok := dataURL(c.ImageURL)
			if !ok {
				continue
			}
			position++
			sp := store.Spotted{
				Kind: "picture", MediaType: media, Fingerprint: hashBytes(data), Bytes: int64(len(data)),
				MessageTime: line.Timestamp, Position: position,
			}
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				sp.Width, sp.Height = cfg.Width, cfg.Height
			}
			found = append(found, sp)
		case "input_file":
			position++
			sp := store.Spotted{Kind: "document", Name: c.Filename, MessageTime: line.Timestamp, Position: position}
			if media, data, ok := dataURL(c.FileData); ok {
				sp.MediaType, sp.Fingerprint, sp.Bytes = media, hashBytes(data), int64(len(data))
			} else if c.FileURL != "" {
				sp.URL, sp.Fingerprint = c.FileURL, hashBytes([]byte("url:"+c.FileURL))
			} else if c.Filename != "" {
				sp.Fingerprint = hashBytes([]byte("name:" + c.Filename))
			} else {
				continue
			}
			found = append(found, sp)
		}
	}
	return found
}

// dataURL splits "data:image/png;base64,AAAA" into its type and bytes.
func dataURL(s string) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(s, "data:")
	if !ok {
		return "", nil, false
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, false
	}
	media, isBase64 := strings.CutSuffix(meta, ";base64")
	if !isBase64 {
		return media, []byte(payload), true
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, false
	}
	return media, data, true
}
