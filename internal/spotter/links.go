package spotter

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"attachment-memory/internal/store"
)

// maxLinks caps how many addresses one message can register, so a pasted
// log full of addresses does not flood the notes.
const maxLinks = 5

var linkPattern = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\]\)\}]+`)

var videoHosts = []string{"youtube.com", "youtu.be", "vimeo.com", "loom.com", "twitch.tv", "dailymotion.com"}
var videoExts = []string{".mp4", ".mov", ".webm", ".mkv", ".avi", ".m4v"}

// Links finds the web and video addresses a user typed. Addresses on the
// user's own machine or private network are skipped: they are not something
// a later session could learn from.
func Links(prompt, messageTime string) []store.Spotted {
	var found []store.Spotted
	seen := map[string]bool{}
	for _, raw := range linkPattern.FindAllString(prompt, -1) {
		raw = strings.TrimRight(raw, ".,;:!?*_")
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" || private(parsed.Hostname()) {
			continue
		}
		normal := normalise(parsed)
		if seen[normal] {
			continue
		}
		seen[normal] = true
		kind := "link"
		if isVideo(parsed) {
			kind = "video"
		}
		found = append(found, store.Spotted{
			Kind:        kind,
			Fingerprint: hashBytes([]byte("url:" + normal)),
			Name:        parsed.Hostname(),
			URL:         raw,
			MessageTime: messageTime,
			Position:    len(found) + 1,
		})
		if len(found) == maxLinks {
			break
		}
	}
	return found
}

// normalise makes two spellings of the same address share a fingerprint.
func normalise(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	p := strings.TrimRight(u.EscapedPath(), "/")
	out := host + p
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

func private(host string) bool {
	host = strings.ToLower(host)
	switch {
	case host == "localhost", host == "0.0.0.0", host == "::1",
		strings.HasSuffix(host, ".local"), strings.HasSuffix(host, ".internal"),
		strings.HasPrefix(host, "127."), strings.HasPrefix(host, "10."),
		strings.HasPrefix(host, "192.168."), strings.HasPrefix(host, "169.254."):
		return true
	}
	if strings.HasPrefix(host, "172.") {
		parts := strings.Split(host, ".")
		if len(parts) > 1 {
			switch parts[1] {
			case "16", "17", "18", "19", "20", "21", "22", "23", "24", "25", "26", "27", "28", "29", "30", "31":
				return true
			}
		}
	}
	return !strings.Contains(host, ".")
}

func isVideo(u *url.URL) bool {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, v := range videoHosts {
		if host == v || strings.HasSuffix(host, "."+v) {
			return true
		}
	}
	ext := strings.ToLower(path.Ext(u.Path))
	for _, v := range videoExts {
		if ext == v {
			return true
		}
	}
	return false
}
