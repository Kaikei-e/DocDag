package cmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/parse"
)

// isManagedMarkdown reports whether path names a non-exempt Markdown file
// directly inside one of cfg's managed document directories. Non-existent
// paths are allowed so pre-create hints and post-delete hooks do not require
// the file to exist on disk.
func isManagedMarkdown(path string, cfg config.Config) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	if strings.HasSuffix(path, "/") || strings.HasSuffix(path, "\\") {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return false
	}
	if filepath.Ext(abs) != ".md" {
		return false
	}
	dirs := corpusDirs(cfg)
	if len(dirs) == 0 {
		return false
	}
	parentNorm := normalizeDir(filepath.Dir(abs))
	matchedDir := ""
	for _, d := range dirs {
		if normalizeDir(d) == parentNorm {
			matchedDir = d
			break
		}
	}
	if matchedDir == "" {
		return false
	}
	name := filepath.Base(abs)
	if parse.IsExempt(name, matchedDir, cfg) || parse.IsExempt(name, parentNorm, cfg) {
		return false
	}
	return true
}

// normalizeDir returns a cleaned, symlink-resolved path for dir, walking up to
// the nearest existing ancestor when dir itself does not exist on disk yet.
func normalizeDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir)
	}
	cur := abs
	var tail []string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
