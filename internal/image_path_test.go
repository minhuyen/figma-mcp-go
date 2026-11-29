package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

// The smallest valid PNG header is enough for content sniffing.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

func TestLoadImagePathEncodesAnImageInTheTempDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(path, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	got, err := loadImagePath(path, t.TempDir())
	if err != nil {
		t.Fatalf("loadImagePath: %v", err)
	}
	if want := base64.StdEncoding.EncodeToString(pngBytes); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLoadImagePathResolvesRelativeToWorkDir(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "a.png"), pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadImagePath("a.png", work); err != nil {
		t.Fatalf("loadImagePath: %v", err)
	}
}

func TestLoadImagePathRejectsANonImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.png")
	if err := os.WriteFile(path, []byte("just some text"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := loadImagePath(path, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "PNG, JPEG or GIF") {
		t.Fatalf("want a not-an-image error, got %v", err)
	}
}

func TestLoadImagePathRejectsAPathOutsideTheAllowedRoots(t *testing.T) {
	_, err := loadImagePath("/etc/hosts", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "allowed roots") {
		t.Fatalf("want an allowed-roots error, got %v", err)
	}
}

func TestLoadImagePathReportsAMissingFile(t *testing.T) {
	_, err := loadImagePath(filepath.Join(t.TempDir(), "gone.png"), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "gone.png") {
		t.Fatalf("want an error naming the file, got %v", err)
	}
}

// import_image reads imagePath in the handler: a bad file fails before anything
// is sent, and a good one gets as far as the (absent) plugin.
func TestImportImageToolReadsImagePath(t *testing.T) {
	s := newTestServer()
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.png")
	good := filepath.Join(dir, "good.png")
	if err := os.WriteFile(bad, []byte("text"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}

	out := toolCallText(t, s, "import_image", map[string]interface{}{"imagePath": bad})
	if !strings.Contains(out, "PNG, JPEG or GIF") {
		t.Errorf("bad file: want a not-an-image error, got %s", out)
	}

	out = toolCallText(t, s, "import_image", map[string]interface{}{"imagePath": good, "parentId": "1:2"})
	if strings.Contains(out, "imagePath") || strings.Contains(out, "imageData") {
		t.Errorf("good file: should pass validation and reach the transport, got %s", out)
	}
}

func toolCallText(t *testing.T, s interface {
	HandleMessage(context.Context, json.RawMessage) mcp.JSONRPCMessage
}, name string, args map[string]interface{}) string {
	t.Helper()
	msg, _ := json.Marshal(map[string]interface{}{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]interface{}{"name": name, "arguments": args}})
	raw, _ := json.Marshal(s.HandleMessage(context.Background(), msg))
	return string(raw)
}
