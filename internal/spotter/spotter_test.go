package spotter

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"attachment-memory/internal/testkit"
)

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestPastedPictureIsFoundWithItsRealFingerprint(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	pic := testkit.PNG(1)
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:00:00.123Z", "look at this", pic))
	found, offset, err := ScanClaudeCode(record, 0)
	if err != nil || len(found) != 1 {
		t.Fatalf("found %d, err %v", len(found), err)
	}
	got := found[0]
	if got.Fingerprint != sum(pic) || got.Bytes != int64(len(pic)) {
		t.Errorf("fingerprint or size is not of the real bytes: %+v", got)
	}
	if got.Kind != "picture" || got.MediaType != "image/png" || got.Width != 40 || got.Height != 30 {
		t.Errorf("wrong description: %+v", got)
	}
	if got.MessageTime != "2026-11-28T10:00:00.123Z" || got.Position != 1 {
		t.Errorf("wrong place: %+v", got)
	}
	info, _ := os.Stat(record)
	if offset != info.Size() {
		t.Errorf("offset %d, file size %d", offset, info.Size())
	}
}

func TestOnlyTheNewPartIsRead(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:00:00Z", "one", testkit.PNG(1)))
	_, offset, _ := ScanClaudeCode(record, 0)
	if again, _, _ := ScanClaudeCode(record, offset); len(again) != 0 {
		t.Error("the same picture was found twice")
	}
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:05:00Z", "two", testkit.PNG(2), testkit.PNG(3)))
	found, _, _ := ScanClaudeCode(record, offset)
	if len(found) != 2 || found[0].Position != 1 || found[1].Position != 2 {
		t.Errorf("found %+v", found)
	}
}

func TestHalfWrittenLineWaitsForNextTime(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	full := testkit.UserLine("2026-11-28T10:00:00Z", "one", testkit.PNG(1))
	testkit.Append(t, record, full[:60])
	found, offset, _ := ScanClaudeCode(record, 0)
	if len(found) != 0 || offset != 0 {
		t.Fatalf("read a half-written line: %d found, offset %d", len(found), offset)
	}
	testkit.Append(t, record, full[60:])
	if found, _, _ := ScanClaudeCode(record, offset); len(found) != 1 {
		t.Error("missed the picture once the line was complete")
	}
}

func TestAssistantScreenshotsAndSideConversationsAreSkipped(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	testkit.Append(t, record, testkit.ToolScreenshotLine("2026-11-28T10:00:00Z", testkit.PNG(1)))
	testkit.Append(t, record, testkit.SubagentLine("2026-11-28T10:00:01Z", testkit.PNG(2)))
	testkit.Append(t, record, `{"type":"user","message":{"content":"plain text mentioning \"image\""}}`+"\n")
	testkit.Append(t, record, "this line is not json but says \"image\"\n")
	if found, _, err := ScanClaudeCode(record, 0); err != nil || len(found) != 0 {
		t.Errorf("found %d, err %v", len(found), err)
	}
}

func TestRewrittenRecordStartsAgain(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:00:00Z", "one", testkit.PNG(1)))
	if found, _, _ := ScanClaudeCode(record, 999999); len(found) != 1 {
		t.Error("an offset past the end should restart from the top")
	}
}

func TestMissingRecordIsAnErrorNotACrash(t *testing.T) {
	if _, _, err := ScanClaudeCode(filepath.Join(t.TempDir(), "none.jsonl"), 0); err == nil {
		t.Error("expected an error")
	}
}

func TestReferencedPDFIsFingerprintedByContents(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "Report Q3.pdf")
	body := []byte("%PDF-1.7 pretend")
	os.WriteFile(pdf, body, 0o600)
	record := filepath.Join(dir, "s.jsonl")
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:00:00Z", `read @"Report Q3.pdf" and @gone.pdf`)+
		testkit.PDFReferenceLine("2026-11-28T10:00:00Z", pdf, int64(len(body))))
	found, _, _ := ScanClaudeCode(record, 0)
	if len(found) != 1 || found[0].Kind != "document" || found[0].Name != "Report Q3.pdf" || found[0].Fingerprint != sum(body) {
		t.Errorf("found %+v", found)
	}
	// A file that has since been deleted still gets a stable fingerprint.
	testkit.Append(t, record, testkit.PDFReferenceLine("2026-11-28T10:01:00Z", filepath.Join(dir, "gone.pdf"), 123))
	testkit.Append(t, record, testkit.PDFReferenceLine("2026-11-28T10:02:00Z", filepath.Join(dir, "gone.pdf"), 123))
	found, _, _ = ScanClaudeCode(record, 0)
	if len(found) != 3 || found[1].Fingerprint == "" || found[1].Fingerprint != found[2].Fingerprint {
		t.Errorf("unstable fingerprint for a missing file: %+v", found)
	}
}

func TestLinksTheUserTyped(t *testing.T) {
	prompt := "read https://Code.Claude.com/docs/en/hooks/ and (https://www.youtube.com/watch?v=abc123), " +
		"not http://localhost:3000/x or http://192.168.1.4/admin. Again: https://code.claude.com/docs/en/hooks"
	found := Links(prompt, "2026-11-28T10:00:00Z")
	if len(found) != 2 {
		t.Fatalf("found %d links: %+v", len(found), found)
	}
	if found[0].Kind != "link" || found[0].URL != "https://Code.Claude.com/docs/en/hooks/" {
		t.Errorf("first link: %+v", found[0])
	}
	if found[1].Kind != "video" || found[1].URL != "https://www.youtube.com/watch?v=abc123" {
		t.Errorf("second link: %+v", found[1])
	}
	same := Links("https://code.claude.com/docs/en/hooks", "x")
	if same[0].Fingerprint != found[0].Fingerprint {
		t.Error("two spellings of one address got different fingerprints")
	}
}

func TestLinksAreCapped(t *testing.T) {
	prompt := ""
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		prompt += " https://example.com/" + name
	}
	if found := Links(prompt, "x"); len(found) != maxLinks {
		t.Errorf("found %d, want %d", len(found), maxLinks)
	}
}

func TestCodexPicturesAreFoundAndToolPicturesSkipped(t *testing.T) {
	record := filepath.Join(t.TempDir(), "rollout.jsonl")
	pic, own := testkit.PNG(3), testkit.PNG(4)
	testkit.Append(t, record, testkit.CodexUserLine("2026-11-28T10:00:00.000Z", "see this", pic)+
		testkit.CodexToolPictureLine("2026-11-28T10:00:05.000Z", own))
	found, _, err := ScanCodex(record, 0)
	if err != nil || len(found) != 1 {
		t.Fatalf("found %d, err %v", len(found), err)
	}
	if found[0].Fingerprint != sum(pic) || found[0].Kind != "picture" || found[0].Width != 40 {
		t.Errorf("wrong picture: %+v", found[0])
	}
}

func TestAMessageAndItsFileReadInTwoGoes(t *testing.T) {
	record := filepath.Join(t.TempDir(), "s.jsonl")
	testkit.Append(t, record, testkit.UserLine("2026-11-28T10:00:00Z", "see @~/Downloads/a.log"))
	_, offset, _ := ScanClaudeCode(record, 0)
	testkit.Append(t, record, testkit.FileLine("2026-11-28T10:00:00Z", "/x/Downloads/a.log", "text")+
		testkit.FileLine("2026-11-28T10:00:00Z", "/x/Downloads/b.log", "text"))
	if found, _, _ := ScanClaudeCode(record, offset); len(found) != 1 || found[0].Name != "a.log" {
		t.Errorf("want only the named file, found %+v", found)
	}
}
