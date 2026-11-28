// Package testkit builds made-up Claude Code session records and pictures
// for tests. Nothing here is used by the program itself.
package testkit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// PNG draws a small picture that differs by seed.
func PNG(seed int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{uint8(seed * 37), uint8(seed * 91), 120, 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// TextPNG draws lines of text large enough for an assistant to read.
func TextPNG(lines ...string) []byte {
	const scale, lineHeight, margin = 3, 18, 12
	width := 0
	for _, line := range lines {
		if w := len(line) * 7; w > width {
			width = w
		}
	}
	small := image.NewRGBA(image.Rect(0, 0, width+2*margin, len(lines)*lineHeight+2*margin))
	draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
	drawer := &font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13}
	for i, line := range lines {
		drawer.Dot = fixed.P(margin, margin+13+i*lineHeight)
		drawer.DrawString(line)
	}
	big := image.NewRGBA(image.Rect(0, 0, small.Bounds().Dx()*scale, small.Bounds().Dy()*scale))
	for y := 0; y < big.Bounds().Dy(); y++ {
		for x := 0; x < big.Bounds().Dx(); x++ {
			big.Set(x, y, small.At(x/scale, y/scale))
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, big)
	return buf.Bytes()
}

// ImageBlock is a pasted picture as Claude Code stores it.
func ImageBlock(data []byte) map[string]any {
	return map[string]any{
		"type": "image",
		"source": map[string]any{
			"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(data),
		},
	}
}

// UserLine is a user message holding pictures and text.
func UserLine(when, text string, pictures ...[]byte) string {
	var content []any
	for _, data := range pictures {
		content = append(content, ImageBlock(data))
	}
	content = append(content, map[string]any{"type": "text", "text": text})
	return line(map[string]any{
		"type": "user", "timestamp": when, "entrypoint": "claude-desktop",
		"message": map[string]any{"role": "user", "content": content},
	})
}

// ToolScreenshotLine is a screenshot the assistant took by itself.
func ToolScreenshotLine(when string, data []byte) string {
	return line(map[string]any{
		"type": "user", "timestamp": when,
		"message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": []any{ImageBlock(data)}},
		}},
	})
}

// SubagentLine is a picture inside a helper agent's side conversation.
func SubagentLine(when string, data []byte) string {
	return line(map[string]any{
		"type": "user", "timestamp": when, "isSidechain": true,
		"message": map[string]any{"role": "user", "content": []any{ImageBlock(data)}},
	})
}

// PDFReferenceLine is a PDF the user pointed to on disk.
func PDFReferenceLine(when, path string, size int64) string {
	return line(map[string]any{
		"type": "attachment", "timestamp": when,
		"attachment": map[string]any{"type": "pdf_reference", "filename": path, "pageCount": 3, "fileSize": size},
	})
}

// TextPDF draws a one-page PDF holding the given lines of text, readable by
// any PDF reader. Lines must not contain parentheses or backslashes.
func TextPDF(lines ...string) []byte {
	var text strings.Builder
	text.WriteString("BT /F1 14 Tf 72 720 Td 18 TL")
	for _, l := range lines {
		fmt.Fprintf(&text, " (%s) '", l)
	}
	text.WriteString(" ET")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", text.Len(), text.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, obj := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

// CodexUserLine is a user message with pictures as Codex records it.
func CodexUserLine(when, text string, pictures ...[]byte) string {
	var content []any
	for _, pic := range pictures {
		content = append(content, map[string]any{"type": "input_text", "text": `<image name=[Image #1]>`})
		content = append(content, map[string]any{"type": "input_image", "image_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic)})
	}
	content = append(content, map[string]any{"type": "input_text", "text": text})
	return line(map[string]any{"timestamp": when, "type": "response_item",
		"payload": map[string]any{"type": "message", "role": "user", "content": content}})
}

// CodexToolPictureLine is a picture the assistant itself looked at in Codex.
func CodexToolPictureLine(when string, pic []byte) string {
	return line(map[string]any{"timestamp": when, "type": "response_item",
		"payload": map[string]any{"type": "function_call_output", "output": []any{
			map[string]any{"type": "input_image", "image_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic)},
		}}})
}

// FileLine is a file the user named in a message, such as "@report.pdf",
// as Claude Code records it. contentType is "text", "pdf" or "image".
func FileLine(when, path, contentType string) string {
	return line(map[string]any{
		"type": "attachment", "timestamp": when,
		"attachment": map[string]any{
			"type": "file", "filename": path, "displayPath": filepath.Base(path),
			"content": map[string]any{"type": contentType, "file": map[string]any{"filePath": path, "base64": "", "originalSize": 10}},
		},
	})
}

func line(v any) string {
	data, _ := json.Marshal(v)
	return string(data) + "\n"
}

// Append adds text to a session record file.
func Append(t *testing.T, path string, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
}
