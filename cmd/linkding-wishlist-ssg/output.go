package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// writeStats counts what writeFiles did to the output directory.
type writeStats struct {
	written, unchanged, removed int
}

// writeFiles makes outDir hold exactly files, plus whatever already sits under
// one of the keep prefixes (slash-separated, relative to outDir). A file whose
// content is already on disk is left alone, so it keeps its modification time
// and `rsync -t` skips it on the next publish.
//
// Stale files go first, so a path that turns from a file into a directory (or
// back) never collides with its old self.
func writeFiles(outDir string, files map[string][]byte, keep ...string) (writeStats, error) {
	var stats writeStats
	if err := ensureSafeOutputDir(outDir); err != nil {
		return stats, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return stats, err
	}

	removed, err := removeStale(outDir, files, keep)
	if err != nil {
		return stats, err
	}
	stats.removed = removed

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		path := filepath.Join(outDir, filepath.FromSlash(name))
		if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, files[name]) {
			stats.unchanged++
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return stats, err
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return stats, err
		}
		stats.written++
	}
	return stats, nil
}

// removeStale deletes every file under outDir that is neither in files nor
// under a keep prefix, then every directory left empty.
func removeStale(outDir string, files map[string][]byte, keep []string) (int, error) {
	kept := func(rel string) bool {
		for _, prefix := range keep {
			if rel == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(rel, prefix) {
				return true
			}
		}
		return false
	}

	removed := 0
	var dirs []string
	err := filepath.WalkDir(outDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == outDir {
			return nil
		}
		rel, err := filepath.Rel(outDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if kept(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if _, ok := files[rel]; ok {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		removed++
		return nil
	})
	if err != nil {
		return removed, err
	}

	// Deepest first, so a parent is only tried once its children are gone.
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
			if err := os.Remove(dir); err != nil {
				return removed, err
			}
		}
	}
	return removed, nil
}
