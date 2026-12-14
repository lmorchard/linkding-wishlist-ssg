package main

// The overlay script is a progressive enhancement for the gift-claim feature: it
// adds a claim control when the visitor holds a credential, and does nothing
// otherwise. The build must emit it only when configured, so a deployment without
// an overlay renders exactly as before and never contacts a service.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlayScriptAbsentByDefault(t *testing.T) {
	server, _ := startFixtureServer(t)
	app, _, stderr := newTestApp(server.URL)
	outDir := filepath.Join(t.TempDir(), "site")

	if exit := runBuild(t, app, "--out", outDir); exit != 0 {
		t.Fatalf("exit = %d, stderr:\n%s", exit, stderr.String())
	}

	index, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "outpost-storage") {
		t.Errorf("default build references outpost-storage:\n%s", index)
	}
}

func TestOverlayScriptEmittedWhenConfigured(t *testing.T) {
	server, _ := startFixtureServer(t)
	app, _, stderr := newTestApp(server.URL)
	outDir := filepath.Join(t.TempDir(), "site")

	const src = "https://outpost-storage.lmorchard.com/client/shim.js"
	if exit := runBuild(t, app, "--out", outDir, "--overlay-script", src); exit != 0 {
		t.Fatalf("exit = %d, stderr:\n%s", exit, stderr.String())
	}

	index, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(index)

	if !strings.Contains(html, src) {
		t.Fatalf("index missing the overlay script tag:\n%s", html)
	}
	// Absolute URL, not base-joined: the overlay lives on another origin.
	if strings.Contains(html, "/"+src) {
		t.Errorf("overlay URL was base-joined:\n%s", html)
	}
	// defer keeps it off the critical path; the page must render without it.
	if !strings.Contains(html, `<script defer src="`+src+`">`) {
		t.Errorf("overlay script is not deferred:\n%s", html)
	}
}
