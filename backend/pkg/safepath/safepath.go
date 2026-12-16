// Package safepath resolves filesystem paths that must stay inside a base
// directory, defeating ".." traversal, sibling-prefix confusion and symlink
// escapes.
package safepath

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// resolveExisting resolves symlinks in the longest existing ancestor of path
// and re-appends the not-yet-existing tail. path must be absolute.
func resolveExisting(path string) (string, error) {
	path = filepath.Clean(path)
	tail := []string{}
	cur := path
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("safepath: no existing ancestor for %q", path)
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// within reports whether target equals base or is under base. Both must be
// absolute and cleaned. The check is segment-aware (filepath.Rel), so
// "/srv/root-evil" is not within "/srv/root".
func within(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ResolveWithin returns candidate resolved against base, guaranteeing the
// result stays inside base after symlink resolution of every existing
// component. candidate may be relative (joined to base) or absolute (must
// already be inside base). The returned path has symlinks in its existing
// prefix resolved, so callers must use the returned value, not candidate.
func ResolveWithin(base, candidate string) (string, error) {
	if strings.TrimSpace(base) == "" {
		return "", fmt.Errorf("safepath: empty base directory")
	}
	if strings.TrimSpace(candidate) == "" {
		return "", fmt.Errorf("safepath: empty path")
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	resolvedBase, err := resolveExisting(absBase)
	if err != nil {
		return "", err
	}

	joined := candidate
	if !filepath.IsAbs(joined) {
		joined = filepath.Join(absBase, candidate)
	}
	joined = filepath.Clean(joined)

	// Lexical check first (against both the raw and resolved base, since
	// base itself may be reached through a symlink).
	if !within(absBase, joined) && !within(resolvedBase, joined) {
		return "", fmt.Errorf("safepath: path %q escapes base directory", candidate)
	}

	resolved, err := resolveExisting(joined)
	if err != nil {
		return "", err
	}
	if !within(resolvedBase, resolved) {
		return "", fmt.Errorf("safepath: path %q escapes base directory via symlink", candidate)
	}
	return resolved, nil
}

// SafeJoin joins elems onto base and guarantees the result stays inside
// base. Any element that is absolute or escapes via ".." is rejected.
func SafeJoin(base string, elems ...string) (string, error) {
	for _, e := range elems {
		if filepath.IsAbs(e) {
			return "", fmt.Errorf("safepath: absolute path element %q not allowed", e)
		}
	}
	if len(elems) == 0 {
		return ResolveWithin(base, ".")
	}
	return ResolveWithin(base, filepath.Join(elems...))
}

// IsWithin is the boolean form of ResolveWithin for existing call sites
// that already hold a joined path.
func IsWithin(base, candidate string) bool {
	_, err := ResolveWithin(base, candidate)
	return err == nil
}
