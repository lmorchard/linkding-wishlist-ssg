package render

// The overlay script is a progressive enhancement for the gift-claim feature
// (outpost-storage). The build emits the tag only when configured, so a site
// without an overlay renders exactly as before and never contacts a service.

import (
	"html/template"
	"strings"
	"testing"

	"github.com/lmorchard/linkding-wishlist-ssg/internal/model"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/siteconfig"
	design "github.com/lmorchard/outpost-design"
)

// parseTestTemplates mirrors Site()'s func map so a template can be exercised
// without building a whole site.
func parseTestTemplates(t *testing.T) *template.Template {
	t.Helper()
	tmpl, err := template.New("site").Funcs(template.FuncMap{
		"designCSS":    func() template.CSS { return design.CSS() },
		"designMazeJS": func() template.JS { return design.MazeJS() },
		"outpostNav":   func() template.HTML { return design.OutpostNav("wishlist") },
		"siteBranding": func(slug, title, homeHref string) template.HTML {
			return design.SiteBranding(slug, title, homeHref)
		},
		"favicon": func() template.HTML { return design.FaviconHTML() },
	}).ParseFS(assetsFS, "assets/*.html")
	if err != nil {
		t.Fatalf("parsing templates: %v", err)
	}
	return tmpl
}

func renderHead(t *testing.T, overlay string) string {
	t.Helper()
	view := pageView{
		Title:      "Wishlist",
		SiteTitle:  "Wishlist",
		Heading:    "Wishlist",
		CSSHref:    "/assets/style.css",
		HomeHref:   "/",
		Tag:        "wishlist",
		OverlaySrc: overlay,
	}
	body, err := execute(parseTestTemplates(t), "head", view)
	if err != nil {
		t.Fatalf("rendering head: %v", err)
	}
	return string(body)
}

func TestOverlayTagAbsentWhenUnconfigured(t *testing.T) {
	html := renderHead(t, "")
	if strings.Contains(html, "outpost-storage") {
		t.Errorf("head references outpost-storage with no overlay configured:\n%s", html)
	}
	if strings.Contains(html, "shim.js") {
		t.Errorf("head references shim.js with no overlay configured:\n%s", html)
	}
}

func TestOverlayTagEmittedWhenConfigured(t *testing.T) {
	const src = "https://outpost-storage.lmorchard.com/client/shim.js"
	html := renderHead(t, src)

	if !strings.Contains(html, src) {
		t.Fatalf("head missing the overlay URL:\n%s", html)
	}
	// Absolute, not base-joined: the overlay is served from another origin.
	if strings.Contains(html, "/"+src) {
		t.Errorf("overlay URL was base-joined:\n%s", html)
	}
	// defer keeps it off the critical path — the page must render without it.
	if !strings.Contains(html, `<script defer src="`+src+`">`) {
		t.Errorf("overlay script is not deferred:\n%s", html)
	}
	// It must land in <head>, after the site's own script.
	if strings.Index(html, "shim.js") > strings.Index(html, "</head>") {
		t.Errorf("overlay script emitted outside head:\n%s", html)
	}
}

// The default config leaves it empty, so nothing has to be unset to get today's
// behaviour back.
func TestDefaultConfigHasNoOverlay(t *testing.T) {
	if got := siteconfig.Default().OverlayScript; got != "" {
		t.Errorf("Default().OverlayScript = %q, want empty", got)
	}
}

// The overlay URL must not be brand-joined from base-url, so a site served under
// a path prefix still points at the absolute service URL.
func TestOverlayNotAffectedByBaseURL(t *testing.T) {
	const src = "https://outpost-storage.lmorchard.com/client/shim.js"
	dataset := model.Dataset{
		Items: []model.Item{{
			ID:    "abc123",
			URL:   "https://example.com/a",
			Title: "Item",
			Tags:  []string{"wishlist"},
		}},
	}
	files, err := Site(dataset, Options{
		BaseURL: "/prefix/",
		Tag:     "wishlist",
		Config:  siteconfig.Config{OverlayScript: src},
	})
	if err != nil {
		t.Fatalf("Site: %v", err)
	}
	index, ok := files["index.html"]
	if !ok {
		t.Fatal("no index.html produced")
	}
	if !strings.Contains(string(index), `<script defer src="`+src+`">`) {
		t.Errorf("overlay URL was altered by base-url:\n%s", index)
	}
}
