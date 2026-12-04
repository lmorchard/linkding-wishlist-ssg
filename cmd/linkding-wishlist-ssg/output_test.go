package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func modTime(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func TestWriteFilesLeavesUnchangedFilesAlone(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "site")
	files := map[string][]byte{
		"index.html":        []byte("home"),
		"item/a/index.html": []byte("a"),
	}
	if _, err := writeFiles(outDir, files); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	for name := range files {
		if err := os.Chtimes(filepath.Join(outDir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}

	files["item/a/index.html"] = []byte("a, repriced")
	stats, err := writeFiles(outDir, files)
	if err != nil {
		t.Fatal(err)
	}
	if stats != (writeStats{written: 1, unchanged: 1}) {
		t.Errorf("stats = %+v, want 1 written, 1 unchanged", stats)
	}
	if !modTime(t, filepath.Join(outDir, "index.html")).Equal(old) {
		t.Error("an unchanged file was rewritten")
	}
	if got := string(readFile(t, filepath.Join(outDir, "item/a/index.html"))); got != "a, repriced" {
		t.Errorf("changed file holds %q", got)
	}
}

func TestWriteFilesRemovesStaleOutputButKeepsPrefixes(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "site")
	writeTestFile(t, filepath.Join(outDir, "gone/index.html"), "old item")
	writeTestFile(t, filepath.Join(outDir, "thumbs/abc.jpg"), "jpeg")
	// A page that was a file becomes a directory, and one that was a
	// directory becomes a file.
	writeTestFile(t, filepath.Join(outDir, "about"), "old about")
	writeTestFile(t, filepath.Join(outDir, "feed/index.xml"), "old feed")

	files := map[string][]byte{
		"index.html":       []byte("home"),
		"about/index.html": []byte("about"),
		"feed":             []byte("feed"),
	}
	stats, err := writeFiles(outDir, files, "thumbs/")
	if err != nil {
		t.Fatal(err)
	}
	if stats.removed != 3 {
		t.Errorf("removed %d stale files, want 3", stats.removed)
	}
	if _, err := os.Stat(filepath.Join(outDir, "gone")); !os.IsNotExist(err) {
		t.Errorf("stale directory survived: %v", err)
	}
	if got := string(readFile(t, filepath.Join(outDir, "thumbs/abc.jpg"))); got != "jpeg" {
		t.Errorf("kept thumbnail holds %q", got)
	}
	for name, want := range files {
		if got := string(readFile(t, filepath.Join(outDir, name))); got != string(want) {
			t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
}

func TestWriteFilesRefusesUnsafeOutputDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := writeFiles(".", map[string][]byte{"index.html": []byte("x")}); err == nil ||
		!strings.Contains(err.Error(), "current directory") {
		t.Fatalf("err = %v, want a refusal to wipe the current directory", err)
	}
}

func TestBuildTwiceWritesNothingTheSecondTime(t *testing.T) {
	server, _ := startFixtureServer(t)
	outDir := filepath.Join(t.TempDir(), "site")

	app, stdout, stderr := newTestApp(server.URL)
	if exit := runBuild(t, app, "--out", outDir); exit != 0 {
		t.Fatalf("first build: exit %d, stderr:\n%s", exit, stderr.String())
	}
	app, stdout, stderr = newTestApp(server.URL)
	if exit := runBuild(t, app, "--out", outDir); exit != 0 {
		t.Fatalf("second build: exit %d, stderr:\n%s", exit, stderr.String())
	}
	if !strings.Contains(stdout.String(), "output: 0 file(s) written") {
		t.Errorf("second build rewrote files:\n%s", stdout.String())
	}
}
