package internal

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The pairing token authenticates the Figma plugin (on /ws) and followers
// (on /rpc) to the leader. It lives in a file only this OS user can read, so
// every server process of the user shares it and it survives restarts: the
// plugin is paired once and stays paired.

const tokenBytes = 32

// DefaultTokenDir is where the server keeps its pairing token.
func DefaultTokenDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "figma-mcp-go"), nil
}

// TokenPath is the pairing token file inside dir.
func TokenPath(dir string) string { return filepath.Join(dir, "token") }

// LoadOrCreateToken returns the token stored in dir, creating it on first use.
// Concurrent callers, including other processes, all get the same token.
func LoadOrCreateToken(dir string) (string, error) {
	path := TokenPath(dir)
	if tok, err := readToken(path); err == nil || !errors.Is(err, os.ErrNotExist) {
		return tok, err
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	// Write a complete temp file, then hard-link it into place: the link
	// fails if another process won the race, and readers never see a
	// partially written token.
	tmp, err := os.CreateTemp(dir, "token-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.WriteString(hex.EncodeToString(raw) + "\n"); err != nil {
		tmp.Close()
		return "", err
	}
	// Flush before linking, so a crash cannot leave the real path pointing at an empty file.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return readToken(path)
}

func readToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(b))
	if _, err := hex.DecodeString(tok); err != nil || len(tok) != 2*tokenBytes {
		return "", fmt.Errorf("pairing token file %s is corrupt; delete it and restart to create a new one", path)
	}
	return tok, nil
}

// TokenFingerprint is a short, non-secret identifier of a token. Comparing the
// fingerprint in the server log with the one `figma-mcp-go token` prints shows
// whether both read the same token file.
func TokenFingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])[:8]
}

// tokenMatches reports whether got equals want in constant time. An empty
// want matches nothing, so a server without a token rejects every client.
func tokenMatches(got, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
