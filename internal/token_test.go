package internal

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestLoadOrCreateTokenPersists(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "figma-mcp-go")

	first, err := LoadOrCreateToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 {
		t.Fatalf("want a 64-char hex token, got %q", first)
	}
	second, err := LoadOrCreateToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("token changed between calls: %q then %q", first, second)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(TokenPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("token file mode = %o, want 600", perm)
		}
	}
}

// Several server processes start at once; they must all end up with one token.
func TestLoadOrCreateTokenConcurrentCallersAgree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "figma-mcp-go")
	const n = 16
	tokens := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tokens[i], errs[i] = LoadOrCreateToken(dir)
		}(i)
	}
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if tokens[i] != tokens[0] {
			t.Fatalf("caller %d got %q, caller 0 got %q", i, tokens[i], tokens[0])
		}
	}
}

// The fingerprint lets the user check that the terminal's `token` command and
// the running server use the same token file, without printing the token.
func TestTokenFingerprint(t *testing.T) {
	fp := TokenFingerprint(testToken)
	if len(fp) != 8 {
		t.Fatalf("want 8 chars, got %q", fp)
	}
	if fp != TokenFingerprint(testToken) {
		t.Fatal("fingerprint is not deterministic")
	}
	if strings.Contains(testToken, fp) {
		t.Fatalf("fingerprint %q is a substring of the token", fp)
	}
	if fp == TokenFingerprint(strings.Repeat("f", 64)) {
		t.Fatal("different tokens share a fingerprint")
	}
}

func TestCorruptTokenFileIsReported(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(TokenPath(dir), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateToken(dir); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("want a corrupt-file error, got %v", err)
	}
}
