package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// CreatePrivateTempDir creates a temporary directory with 0700 permissions.
func CreatePrivateTempDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// SanitizeFilename ensures a filename has no path traversal components.
func SanitizeFilename(name, tag string) (string, error) {
	base := filepath.Base(name)
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return "", fmt.Errorf("%s Invalid output filename: %q", tag, name)
	}
	return base, nil
}

func matchesAnyExclude(entry string, patterns []string) bool {
	slashed := filepath.ToSlash(entry)
	base := filepath.Base(entry)
	for _, pat := range patterns {
		p := filepath.ToSlash(pat)
		if ok, _ := doublestar.Match(p, slashed); ok {
			return true
		}
		if ok, _ := doublestar.Match(p, base); ok {
			return true
		}
	}
	return false
}

// ExpandFileInputs resolves files, directories, and glob patterns while applying exclusions and symlink rules.
func ExpandFileInputs(inputs, exclude []string, followSymlinks bool, onWarn func(string, ...any), tag string) ([]string, error) {
	var collected []string

	var visit func(entry string) error
	visit = func(entry string) error {
		if strings.ContainsAny(entry, "*?[") {
			matches, err := doublestar.FilepathGlob(entry)
			if err != nil {
				return fmt.Errorf("%s invalid glob pattern %q: %w", tag, entry, err)
			}
			for _, m := range matches {
				if err := visit(m); err != nil {
					return err
				}
			}
			return nil
		}

		if len(exclude) > 0 && matchesAnyExclude(entry, exclude) {
			return nil
		}

		lstat, err := os.Lstat(entry)
		if err != nil {
			return err
		}

		isSymlink := lstat.Mode()&os.ModeSymlink != 0
		if isSymlink && !followSymlinks {
			if onWarn != nil {
				onWarn("%s Skipping symlink: %s", tag, entry)
			}
			return nil
		}

		stat := lstat
		if isSymlink {
			stat, err = os.Stat(entry)
			if err != nil {
				return err
			}
		}

		if stat.IsDir() {
			entries, err := os.ReadDir(entry)
			if err != nil {
				return err
			}
			for _, child := range entries {
				if err := visit(filepath.Join(entry, child.Name())); err != nil {
					return err
				}
			}
			return nil
		}

		collected = append(collected, entry)
		return nil
	}

	for _, input := range inputs {
		if err := visit(input); err != nil {
			return nil, err
		}
	}
	return collected, nil
}
