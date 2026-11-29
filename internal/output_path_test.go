package internal

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveOutputPath(t *testing.T) {
	// workDir is a fresh directory under the system temp dir, so the tests
	// never touch a real project. A second, separate directory stands in for
	// "elsewhere" through a path no root covers.
	workDir := t.TempDir()
	tempDir := os.TempDir()
	elsewhere := "/usr/local/figma-mcp-go-test/shot.png"
	if runtime.GOOS == "windows" {
		t.Skip("absolute path roots are POSIX-specific")
	}

	cases := []struct {
		name    string
		path    string
		want    string // "" with wantErr set
		wantErr string // substring
	}{
		{"relative joins workDir", "shots/a.png", filepath.Join(workDir, "shots/a.png"), ""},
		{"relative escaping rejected", "../a.png", "", "working directory"},
		{"relative deep escape rejected", "shots/../../a.png", "", "working directory"},
		{"absolute inside workDir used as is", filepath.Join(workDir, "shots", "a.png"), filepath.Join(workDir, "shots", "a.png"), ""},
		{"absolute inside temp dir used as is", filepath.Join(tempDir, "figma-save-test", "a.png"), filepath.Join(tempDir, "figma-save-test", "a.png"), ""},
		{"absolute elsewhere rejected", elsewhere, "", "allowed"},
		{"absolute escaping temp via dotdot rejected", filepath.Join(tempDir, "..", "..", "usr", "a.png"), "", "allowed"},
		{"filesystem root rejected", "/", "", "allowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveOutputPath(tc.path, workDir)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want error containing %q, got path %q err %v", tc.wantErr, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveOutputPathErrorNamesRoots(t *testing.T) {
	workDir := t.TempDir()
	_, err := resolveOutputPath("/usr/local/x/shot.png", workDir)
	if err == nil {
		t.Fatal("want error")
	}
	for _, root := range []string{workDir, os.TempDir()} {
		if !strings.Contains(err.Error(), root) {
			t.Errorf("error %q does not name root %q", err, root)
		}
	}
}

// A workDir outside the temp dir still allows absolute paths under itself and
// under the temp dir, and nothing else.
func TestResolveOutputPathOutsideTempWorkDir(t *testing.T) {
	workDir := "/usr/local/some-project"
	got, err := resolveOutputPath(workDir+"/shots/a.png", workDir)
	if err != nil || got != workDir+"/shots/a.png" {
		t.Errorf("inside workDir: got %q, %v", got, err)
	}
	tmpPath := filepath.Join(os.TempDir(), "x", "a.png")
	if got, err := resolveOutputPath(tmpPath, workDir); err != nil || got != tmpPath {
		t.Errorf("inside temp: got %q, %v", got, err)
	}
	if _, err := resolveOutputPath("/usr/local/other/a.png", workDir); err == nil {
		t.Error("sibling of workDir must be rejected")
	}
	if _, err := resolveOutputPath(workDir+"-evil/a.png", workDir); err == nil {
		t.Error("prefix-sharing sibling of workDir must be rejected")
	}
}

// macOS: /tmp and /private/tmp are the same place, as are /var/folders and
// /private/var/folders (what os.TempDir returns).
func TestResolveOutputPathMacTempAliases(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	workDir := "/usr/local/some-project"
	for _, p := range []string{"/tmp/figma-x/a.png", "/private/tmp/figma-x/a.png"} {
		if got, err := resolveOutputPath(p, workDir); err != nil || got != p {
			t.Errorf("%s: got %q, %v", p, got, err)
		}
	}
	// os.TempDir is /var/folders/... and its /private/var/... spelling is the same directory.
	real, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(real, "figma-x", "a.png")
	if got, err := resolveOutputPath(p, workDir); err != nil || got != p {
		t.Errorf("resolved temp spelling %s: got %q, %v", p, got, err)
	}
}

// A symlink inside an allowed root that points outside it must not be a way out.
func TestResolveOutputPathSymlinkEscapeRejected(t *testing.T) {
	workDir := t.TempDir()
	outside := "/usr/local"
	link := filepath.Join(workDir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	// link lives in workDir, which is allowed, but resolves to /usr/local, which is not.
	if got, err := resolveOutputPath(filepath.Join(link, "a.png"), workDir); err == nil {
		t.Errorf("symlink pointing outside every root must be rejected, got %q", got)
	}
}

func TestWriteBase64Overwrite(t *testing.T) {
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	cases := []struct {
		name      string
		existing  string // "" means no file yet
		overwrite bool
		wantErr   string
		wantBody  string
	}{
		{"new file, no overwrite", "", false, "", "new"},
		{"new file, overwrite", "", true, "", "new"},
		{"existing, default refuses", "old content that is longer", false, "already exists", "old content that is longer"},
		{"existing, overwrite replaces and truncates", "old content that is longer", true, "", "new"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sub", "a.png")
			if tc.existing != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tc.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			n, err := writeBase64(enc("new"), path, tc.overwrite)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			} else if n != len("new") {
				t.Errorf("bytes written = %d", n)
			}
			body, _ := os.ReadFile(path)
			if string(body) != tc.wantBody {
				t.Errorf("file body = %q, want %q", body, tc.wantBody)
			}
		})
	}
}

func TestParseSaveItemOverwrite(t *testing.T) {
	item, err := parseSaveItem(map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png"})
	if err != nil || item.Overwrite {
		t.Errorf("default: %+v, %v", item, err)
	}
	item, err = parseSaveItem(map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png", "overwrite": true})
	if err != nil || !item.Overwrite {
		t.Errorf("overwrite true: %+v, %v", item, err)
	}
}
