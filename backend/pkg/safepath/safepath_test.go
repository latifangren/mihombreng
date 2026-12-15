package safepath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoinTraversal(t *testing.T) {
	base := t.TempDir()
	if _, err := SafeJoin(base, "a", "b.yaml"); err != nil {
		t.Fatalf("normal join rejected: %v", err)
	}
	for _, elems := range [][]string{
		{"..", "evil"},
		{"a", "..", "..", "evil"},
		{"/etc/passwd"},
	} {
		if _, err := SafeJoin(base, elems...); err == nil {
			t.Errorf("SafeJoin(%v) should be rejected", elems)
		}
	}
	// Sibling with shared prefix must not pass.
	sibling := base + "-evil"
	if _, err := ResolveWithin(base, filepath.Join(sibling, "x")); err == nil {
		t.Error("sibling-prefix path should be rejected")
	}
	// "..foo" is a legitimate name, not traversal.
	if _, err := SafeJoin(base, "..foo.yaml"); err != nil {
		t.Errorf("..foo.yaml should be allowed: %v", err)
	}
	// Absolute path inside base is allowed (provider path: case).
	inside := filepath.Join(base, "providers", "x.yaml")
	if _, err := ResolveWithin(base, inside); err != nil {
		t.Errorf("absolute inside path rejected: %v", err)
	}
}

func TestSafeJoinSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.yaml"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "linkdir")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := SafeJoin(base, "linkdir", "secret.yaml"); err == nil {
		t.Error("symlinked dir escape should be rejected")
	}
	if err := os.Symlink(filepath.Join(outside, "secret.yaml"), filepath.Join(base, "linkfile.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeJoin(base, "linkfile.yaml"); err == nil {
		t.Error("symlinked file escape should be rejected")
	}
	if IsWithin(base, filepath.Join(base, "linkdir", "secret.yaml")) {
		t.Error("IsWithin should reject symlink escape")
	}
	// Symlink that stays inside is fine and resolves to the target.
	real := filepath.Join(base, "real.yaml")
	if err := os.WriteFile(real, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(base, "alias.yaml")); err != nil {
		t.Fatal(err)
	}
	resolved, err := SafeJoin(base, "alias.yaml")
	if err != nil {
		t.Fatalf("inside symlink rejected: %v", err)
	}
	want, _ := filepath.EvalSymlinks(real)
	if resolved != want {
		t.Errorf("resolved = %q, want %q", resolved, want)
	}
}
