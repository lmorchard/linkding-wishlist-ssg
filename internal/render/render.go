// Package render turns a derived dataset into static HTML and CSS, embedded in
// the binary.
//
// The site is a client-rendered JSON data explorer: the front page carries the
// full item set in a #wishlist-data block and assets/wishlist.js renders it
// into #wishlist-app. The server-rendered cards under #wishlist-app are the
// no-JavaScript fallback, and the front page is the only page built from item
// data.
package render

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lmorchard/linkding-wishlist-ssg/internal/model"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/pages"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/siteconfig"
	design "github.com/lmorchard/outpost-design"
)

//go:embed assets
var assetsFS embed.FS

// Options configures site rendering.
type Options struct {
	BaseURL     string
	Tag         string
	Config      siteconfig.Config
	Now         time.Time
	CustomPages []pages.CustomPage
}

// Site renders every page and returns files keyed by slash-separated relative
// path. Nothing touches disk until the caller decides the build succeeded.
func Site(dataset model.Dataset, opts Options) (map[string][]byte, error) {
	tmpl, err := template.New("site").Funcs(template.FuncMap{
		"designCSS": func() template.CSS {
			return design.CSS()
		},
		"designMazeJS": func() template.JS {
			return design.MazeJS()
		},
		"outpostNav": func() template.HTML {
			return design.OutpostNav("wishlist")
		},
		"siteBranding": func(slug, title, homeHref string) template.HTML {
			return design.SiteBranding(slug, title, homeHref)
		},
		"favicon": func() template.HTML {
			return design.FaviconHTML()
		},
	}).ParseFS(assetsFS, "assets/*.html")
	if err != nil {
		return nil, fmt.Errorf("parsing templates: %w", err)
	}

	css, err := assetsFS.ReadFile("assets/style.css")
	if err != nil {
		return nil, fmt.Errorf("reading embedded CSS: %w", err)
	}

	js, err := assetsFS.ReadFile("assets/wishlist.js")
	if err != nil {
		return nil, fmt.Errorf("reading embedded JS: %w", err)
	}

	itemsByID := make(map[string]model.Item, len(dataset.Items))
	for _, item := range dataset.Items {
		itemsByID[item.ID] = item
	}

	files := make(map[string][]byte, 2+len(dataset.Facets)+1)
	files["assets/style.css"] = css
	files["assets/wishlist.js"] = js

	base := opts.BaseURL

	siteTitle := opts.Config.SiteTitle
	if siteTitle == "" {
		siteTitle = siteconfig.DefaultSiteTitle
	}

	// Build header links from custom markdown pages and arbitrary config links
	headerLinks := make([]linkView, 0, len(opts.CustomPages)+len(opts.Config.HeaderLinks))
	for _, cp := range opts.CustomPages {
		headerLinks = append(headerLinks, linkView{
			Label: cp.Title,
			Href:  joinBase(base, cp.Path),
		})
	}
	for _, hl := range opts.Config.HeaderLinks {
		href := hl.URL
		if strings.HasPrefix(href, "/") {
			href = joinBase(base, href)
		}
		headerLinks = append(headerLinks, linkView{
			Label: hl.Label,
			Href:  href,
		})
	}

	pinned, stream := splitPinned(dataset.Items, opts.Config.PinnedTag)
	// Unavailable items are held out of the front-page stream so the main view
	// stays a live list. They still reach the explorer, which carries every
	// item in #wishlist-data and filters on availability client-side — bury,
	// do not delete.
	stream = availableOnly(stream)
	stream = withinWindow(stream, opts.Config.WindowStart(opts.Now))

	view := pageView{
		Title:     siteTitle,
		SiteTitle: siteTitle,
		Heading:   siteTitle,
		CSSHref:   joinBase(base, "/assets/style.css"),
		JSHref:    joinBase(base, "/assets/wishlist.js"),
		// Absolute URL, not base-joined: the overlay lives on a different origin
		// from the site itself.
		OverlaySrc:  opts.Config.OverlayScript,
		HomeHref:    joinBase(base, "/"),
		Tag:         opts.Tag,
		HeaderLinks: headerLinks,
		PinnedDays:  buildDays(pinned, base, opts.Config.CollapseThreshold),
		Days:        buildDays(stream, base, opts.Config.CollapseThreshold),
		PinnedTag:   opts.Config.PinnedTag,
	}
	for _, facet := range dataset.Facets {
		view.Facets = append(view.Facets, facetLinkView{
			Name: facet.Name,
			Href: joinBase(base, facet.Path),
		})
	}

	// On index.html, feed ALL items into ItemsJSON so client-side explorer has full access
	view.ItemsJSON = buildItemsJSON(dataset.Items, base)

	indexHTML, err := execute(tmpl, "index", view)
	if err != nil {
		return nil, err
	}
	files["index.html"] = indexHTML

	for _, facet := range dataset.Facets {
		facetView := pageView{
			Title:       "Facet: " + facet.Name + " — " + siteTitle,
			SiteTitle:   siteTitle,
			Heading:     "Facet: " + facet.Name,
			CSSHref:     joinBase(base, "/assets/style.css"),
			HomeHref:    joinBase(base, "/"),
			Tag:         opts.Tag,
			HeaderLinks: headerLinks,
		}
		for _, id := range facet.ItemIDs {
			item, ok := itemsByID[id]
			if !ok {
				continue
			}
			facetView.Cards = append(facetView.Cards, cardFor(item, base))
		}
		page, err := execute(tmpl, "facet", facetView)
		if err != nil {
			return nil, err
		}
		files[fileForPath(facet.Path, "/facet/"+escapeSegment(facet.Name)+"/")] = page
	}

	// Render custom markdown pages (e.g. /colophon/, /about/)
	for _, cp := range opts.CustomPages {
		customView := pageView{
			Title:       cp.Title + " — " + siteTitle,
			SiteTitle:   siteTitle,
			Heading:     cp.Title,
			CSSHref:     joinBase(base, "/assets/style.css"),
			HomeHref:    joinBase(base, "/"),
			Tag:         opts.Tag,
			HeaderLinks: headerLinks,
			ContentHTML: cp.ContentHTML,
		}
		pageHTML, err := execute(tmpl, "page", customView)
		if err != nil {
			return nil, fmt.Errorf("rendering custom page %s: %w", cp.Slug, err)
		}
		files[fileForPath(cp.Path, cp.Path)] = pageHTML
	}

	return files, nil
}

type pageView struct {
	Title     string
	SiteTitle string
	Heading   string
	CSSHref   string
	HomeHref  string
	Tag       string
	JSHref    string
	// OverlaySrc is an absolute URL to an optional progressive-enhancement
	// script (the gift-claim overlay). Empty renders no tag.
	OverlaySrc  string
	HeaderLinks []linkView
	ContentHTML template.HTML

	PinnedDays []dayView
	PinnedTag  string

	Facets []facetLinkView
	Cards  []cardView

	Days []dayView

	ItemsJSON template.JS
}

type itemJSONView struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Store       string   `json:"store"`
	StoreHref   string   `json:"store_href"`
	Price       *float64 `json:"price,omitempty"`
	Currency    string   `json:"currency,omitempty"`
	PriceLabel  string   `json:"price_label,omitempty"`
	ImageURL    string   `json:"image_url,omitempty"`
	Description string   `json:"description,omitempty"`
	UserNotes   string   `json:"user_notes,omitempty"`
	Priority    *int     `json:"priority,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Unavailable bool     `json:"unavailable,omitempty"`
	AddedAt     string   `json:"added_at"`
}

type facetLinkView struct {
	Name string
	Href string
}

type cardView struct {
	Title       string
	URL         string
	StoreLabel  string
	StoreHref   string
	Variant     string
	Price       string
	ImageURL    string
	Description string
	UserNotes   string
	Priority    *int
	AddedDate   string
	Unavailable bool
	Archived    bool
}

func cardFor(item model.Item, base string) cardView {
	addedStr := ""
	if !item.AddedAt.IsZero() {
		addedStr = item.AddedAt.Format("Jan 2, 2006")
	}

	card := cardView{
		Title:       item.DisplayTitle(),
		URL:         item.URL,
		StoreLabel:  item.StoreLabel,
		StoreHref:   joinBase(base, storeHref),
		ImageURL:    item.ImageURL,
		Description: item.Description,
		UserNotes:   item.UserNotes(),
		Priority:    item.Overrides.Priority,
		AddedDate:   addedStr,
		Unavailable: item.Unavailable,
		Archived:    item.Archived,
	}
	if card.StoreLabel == "" {
		card.StoreLabel = item.StoreKey
	}
	if item.Overrides.Variant != nil {
		card.Variant = *item.Overrides.Variant
	}
	if item.HasPrice() {
		card.Price = *item.Overrides.Currency + " " +
			strconv.FormatFloat(*item.Overrides.Price, 'f', 2, 64)
	}
	return card
}

// availableOnly drops items the shop reports as unavailable, for views that
// should show a live list. Pinned items are exempt: an editor deliberately
// featuring something outranks a stock flag.
func availableOnly(items []model.Item) []model.Item {
	out := make([]model.Item, 0, len(items))
	for _, item := range items {
		if item.Unavailable {
			continue
		}
		out = append(out, item)
	}
	return out
}

// splitPinned partitions items into pinned and stream. Pinned items are
// removed from the stream so nothing renders twice on one page.
func splitPinned(items []model.Item, pinnedTag string) (pinned, stream []model.Item) {
	if pinnedTag == "" {
		return nil, items
	}
	pinned = make([]model.Item, 0)
	stream = make([]model.Item, 0, len(items))
	for _, item := range items {
		if hasTag(item, pinnedTag) {
			pinned = append(pinned, item)
			continue
		}
		stream = append(stream, item)
	}
	return pinned, stream
}

func hasTag(item model.Item, tag string) bool {
	for _, t := range item.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// withinWindow drops items added before start. A zero start keeps everything.
func withinWindow(items []model.Item, start time.Time) []model.Item {
	if start.IsZero() {
		return items
	}
	kept := make([]model.Item, 0, len(items))
	for _, item := range items {
		if !item.AddedAt.Before(start) {
			kept = append(kept, item)
		}
	}
	return kept
}

func execute(tmpl *template.Template, name string, view pageView) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, view); err != nil {
		return nil, fmt.Errorf("rendering %s page: %w", name, err)
	}
	return buf.Bytes(), nil
}

func joinBase(base, path string) string {
	if base == "" {
		base = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimRight(base, "/") + path
}

func fileForPath(pagePath, fallbackPath string) string {
	if pagePath == "" {
		pagePath = fallbackPath
	}
	return strings.TrimPrefix(pagePath, "/") + "index.html"
}

func escapeSegment(segment string) string {
	escaped := url.PathEscape(segment)
	switch escaped {
	case ".":
		return "%2E"
	case "..":
		return "%2E%2E"
	default:
		return escaped
	}
}

func buildItemsJSON(items []model.Item, base string) template.JS {
	views := make([]itemJSONView, 0, len(items))
	for _, it := range items {
		v := itemJSONView{
			ID:          it.ID,
			Title:       it.DisplayTitle(),
			URL:         it.URL,
			Store:       it.StoreLabel,
			StoreHref:   joinBase(base, storeHref),
			ImageURL:    it.ImageURL,
			Description: it.Description,
			UserNotes:   it.UserNotes(),
			Priority:    it.Overrides.Priority,
			Tags:        it.Tags,
			Unavailable: it.Unavailable,
			AddedAt:     it.AddedAt.Format(time.RFC3339),
		}
		if v.Store == "" {
			v.Store = it.StoreKey
		}
		if it.HasPrice() {
			v.Price = it.Overrides.Price
			v.Currency = *it.Overrides.Currency
			v.PriceLabel = v.Currency + " " + strconv.FormatFloat(*v.Price, 'f', 2, 64)
		}
		views = append(views, v)
	}
	bytes, err := json.Marshal(views)
	if err != nil {
		return template.JS("[]")
	}
	return template.JS(bytes)
}
