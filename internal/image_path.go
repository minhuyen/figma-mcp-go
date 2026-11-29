package internal

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
)

// maxImageBytes caps an imagePath file; Figma rejects images over 4096 px a side
// anyway, and a PNG that size is well under this.
const maxImageBytes = 32 << 20

// loadImagePath reads a local PNG, JPEG or GIF for import_image and returns it as
// base64. The path follows the save_screenshots rule (working directory or the
// OS temp dir), and the file is read by this process, so it works the same for
// a leader and a follower and needs no image server.
func loadImagePath(path, workDir string) (string, error) {
	resolved, err := resolveAllowedPath(path, workDir, "imagePath")
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("imagePath: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("imagePath is a directory: %s", resolved)
	}
	if info.Size() > maxImageBytes {
		return "", fmt.Errorf("imagePath %s is %d bytes; the limit is %d", resolved, info.Size(), maxImageBytes)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", fmt.Errorf("imagePath: %w", err)
	}
	switch kind := http.DetectContentType(data); kind {
	case "image/png", "image/jpeg", "image/gif":
	default:
		return "", fmt.Errorf("imagePath %s is not a PNG, JPEG or GIF (detected %s)", resolved, kind)
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
