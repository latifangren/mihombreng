package mihomo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsPathSafeSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.yaml"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "configs")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if isPathSafe(filepath.Join(base, "configs", "x.yaml"), base) {
		t.Error("symlinked dir escaping base accepted")
	}
	if isPathSafe(filepath.Join(base, "..", "evil.yaml"), base) {
		t.Error("traversal accepted")
	}
	if !isPathSafe(filepath.Join(base, "ok.yaml"), base) {
		t.Error("normal path rejected")
	}
}
