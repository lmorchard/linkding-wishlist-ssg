// Package render turns a derived dataset into static HTML and CSS, embedded in
// the binary. No JavaScript is emitted.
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

	design "github.com/lmorchard/outpost-design"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/model"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/pages"
	"github.com/lmorchard/linkding-wishlist-ssg/internal/siteconfig"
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
	storePaths := make(map[string]string, len(dataset.Stores))
	for _, store := range dataset.Stores {
		storePaths[store.Key] = store.Path
	}
	for _, item := range dataset.Items {
		itemsByID[item.ID] = item
	}

	files := make(map[string][]byte, 2+len(dataset.Stores)+len(dataset.Facets)+1)
	files["assets/style.css"] = css
	files["assets/wishlist.js"] = js

	base := opts.BaseURL
	archives := buildArchives(dataset.Items)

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
	// stays a live list. They still appear on store, tag, and archive pages,
	// which are the complete record — bury, do not delete.
	stream = availableOnly(stream)
	stream = withinWindow(stream, opts.Config.WindowStart(opts.Now))

	view := pageView{
		Title:       siteTitle,
		SiteTitle:   siteTitle,
		Heading:     siteTitle,
		CSSHref:     joinBase(base, "/assets/style.css"),
		JSHref:      joinBase(base, "/assets/wishlist.js"),
		HomeHref:    joinBase(base, "/"),
		StoresHref:  joinBase(base, "/stores/"),
		Tag:         opts.Tag,
		HeaderLinks: headerLinks,
		PinnedDays:  buildDays(pinned, storePaths, base, opts.Config.CollapseThreshold),
		Days:        buildDays(stream, storePaths, base, opts.Config.CollapseThreshold),
		PinnedTag:   opts.Config.PinnedTag,
		TagsHref:    joinBase(base, "/tags/"),
		ItemsJSON:   buildItemsJSON(append(pinned, stream...), storePaths, base),
	}
	for _, facet := range dataset.Facets {
		view.Facets = append(view.Facets, facetLinkView{
			Name: facet.Name,
			Href: joinBase(base, facet.Path),
		})
	}
	for _, year := range archives {
		view.Years = append(view.Years, linkView{
			Label: strconv.Itoa(year.Year),
			Href:  joinBase(base, archiveYearPath(year.Year)),
		})
	}

	// On index.html, feed ALL items into ItemsJSON so client-side explorer has full access
	view.ItemsJSON = buildItemsJSON(dataset.Items, storePaths, base)

	indexHTML, err := execute(tmpl, "index", view)
	if err != nil {
		return nil, err
	}
	files["index.html"] = indexHTML

	for _, store := range dataset.Stores {
		storeView := pageView{
			Title:       store.Label + " — " + siteTitle,
			SiteTitle:   siteTitle,
			Heading:     store.Label,
			CSSHref:     joinBase(base, "/assets/style.css"),
			HomeHref:    joinBase(base, "/"),
			Tag:         opts.Tag,
			HeaderLinks: headerLinks,
		}
		for _, id := range store.ItemIDs {
			item, ok := itemsByID[id]
			if !ok {
				continue
			}
			storeView.Cards = append(storeView.Cards, cardFor(item, storePaths, base))
		}
		var storeItems []model.Item
		for _, id := range store.ItemIDs {
			if item, ok := itemsByID[id]; ok {
				storeItems = append(storeItems, item)
			}
		}
		storeView.ItemsJSON = buildItemsJSON(storeItems, storePaths, base)
		storeView.JSHref = joinBase(base, "/assets/wishlist.js")
		page, err := execute(tmpl, "store", storeView)
		if err != nil {
			return nil, err
		}
		files[fileForPath(store.Path, "/store/"+escapeSegment(store.Key)+"/")] = page
	}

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
			facetView.Cards = append(facetView.Cards, cardFor(item, storePaths, base))
		}
		var facetItems []model.Item
		for _, id := range facet.ItemIDs {
			if item, ok := itemsByID[id]; ok {
				facetItems = append(facetItems, item)
			}
		}
		facetView.ItemsJSON = buildItemsJSON(facetItems, storePaths, base)
		facetView.JSHref = joinBase(base, "/assets/wishlist.js")
		page, err := execute(tmpl, "facet", facetView)
		if err != nil {
			return nil, err
		}
		files[fileForPath(facet.Path, "/facet/"+escapeSegment(facet.Name)+"/")] = page
	}

	storesView := pageView{
		Title:       "Stores — " + siteTitle,
		SiteTitle:   siteTitle,
		Heading:     "Stores",
		CSSHref:     joinBase(base, "/assets/style.css"),
		HomeHref:    joinBase(base, "/"),
		Tag:         opts.Tag,
		HeaderLinks: headerLinks,
		Stores:      buildStoreLinks(dataset.Stores, base),
	}
	storesHTML, err := execute(tmpl, "stores", storesView)
	if err != nil {
		return nil, err
	}
	files["stores/index.html"] = storesHTML

	// Tag pages cover the full history, never the index window: a tag is a way
	// to browse everything matching it, so hiding old items would defeat it.
	tags := buildTags(dataset.Items, opts.Config)
	tagsIndexView := pageView{
		Title:       "Tags — " + siteTitle,
		SiteTitle:   siteTitle,
		Heading:     "Tags",
		CSSHref:     joinBase(base, "/assets/style.css"),
		HomeHref:    joinBase(base, "/"),
		StoresHref:  joinBase(base, "/stores/"),
		Tag:         opts.Tag,
		TagsHref:    joinBase(base, "/tags/"),
		HeaderLinks: headerLinks,
	}
	for _, collection := range tags {
		tagsIndexView.Tags = append(tagsIndexView.Tags, tagLinkView{
			Name:       collection.Name,
			Href:       joinBase(base, collection.Path),
			Count:      len(collection.Items),
			CountLabel: countLabel(len(collection.Items)),
		})
	}
	tagsHTML, err := execute(tmpl, "tags", tagsIndexView)
	if err != nil {
		return nil, err
	}
	files["tags/index.html"] = tagsHTML

	for _, collection := range tags {
		tagView := pageView{
			Title:       collection.Name + " — " + siteTitle,
			SiteTitle:   siteTitle,
			Heading:     collection.Name,
			CSSHref:     joinBase(base, "/assets/style.css"),
			JSHref:      joinBase(base, "/assets/wishlist.js"),
			HomeHref:    joinBase(base, "/"),
			Tag:         opts.Tag,
			TagsHref:    joinBase(base, "/tags/"),
			HeaderLinks: headerLinks,
			Days:        buildDays(collection.Items, storePaths, base, opts.Config.CollapseThreshold),
			ItemsJSON:   buildItemsJSON(collection.Items, storePaths, base),
		}
		page, err := execute(tmpl, "tag", tagView)
		if err != nil {
			return nil, err
		}
		files[fileForPath(collection.Path, collection.Path)] = page
	}

	for _, year := range archives {
		yearView := pageView{
			Title:       fmt.Sprintf("%d — %s", year.Year, siteTitle),
			SiteTitle:   siteTitle,
			Heading:     strconv.Itoa(year.Year),
			CSSHref:     joinBase(base, "/assets/style.css"),
			JSHref:      joinBase(base, "/assets/wishlist.js"),
			HomeHref:    joinBase(base, "/"),
			Tag:         opts.Tag,
			HeaderLinks: headerLinks,
		}
		yearItems := make([]model.Item, 0)
		for _, month := range year.Months {
			yearView.Months = append(yearView.Months, linkView{
				Label: monthLabel(month.Year, month.Month),
				Href:  joinBase(base, archiveMonthPath(month.Year, month.Month)),
			})
			yearItems = append(yearItems, month.Items...)
		}
		yearView.Days = buildDays(yearItems, storePaths, base, opts.Config.CollapseThreshold)
		yearView.ItemsJSON = buildItemsJSON(yearItems, storePaths, base)

		yearPath := archiveYearPath(year.Year)
		yearHTML, err := execute(tmpl, "archive", yearView)
		if err != nil {
			return nil, err
		}
		files[fileForPath(yearPath, yearPath)] = yearHTML

		for _, month := range year.Months {
			monthView := pageView{
				Title:       fmt.Sprintf("%s — %s", monthLabel(month.Year, month.Month), siteTitle),
				SiteTitle:   siteTitle,
				Heading:     monthLabel(month.Year, month.Month),
				CSSHref:     joinBase(base, "/assets/style.css"),
				JSHref:      joinBase(base, "/assets/wishlist.js"),
				HomeHref:    joinBase(base, "/"),
				Tag:         opts.Tag,
				YearHref:    joinBase(base, archiveYearPath(year.Year)),
				YearLabel:   strconv.Itoa(year.Year),
				HeaderLinks: headerLinks,
				Days:        buildDays(month.Items, storePaths, base, opts.Config.CollapseThreshold),
				ItemsJSON:   buildItemsJSON(month.Items, storePaths, base),
			}
			monthPath := archiveMonthPath(month.Year, month.Month)
			monthHTML, err := execute(tmpl, "archive", monthView)
			if err != nil {
				return nil, err
			}
			files[fileForPath(monthPath, monthPath)] = monthHTML
		}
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
	Title       string
	SiteTitle   string
	Heading     string
	CSSHref     string
	HomeHref    string
	Tag         string
	JSHref      string
	HeaderLinks []linkView
	ContentHTML template.HTML

	PinnedDays []dayView
	PinnedTag  string

	Facets []facetLinkView
	Cards  []cardView

	Days     []dayView
	Stores   []storeLinkView
	Years    []linkView
	Tags     []tagLinkView
	TagsHref string
	Months   []linkView

	StoresHref string
	YearHref   string
	YearLabel  string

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

func cardFor(item model.Item, storePaths map[string]string, base string) cardView {
	addedStr := ""
	if !item.AddedAt.IsZero() {
		addedStr = item.AddedAt.Format("Jan 2, 2006")
	}

	card := cardView{
		Title:       item.DisplayTitle(),
		URL:         item.URL,
		StoreLabel:  item.StoreLabel,
		StoreHref:   joinBase(base, storePathFor(item, storePaths)),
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

func buildItemsJSON(items []model.Item, storePaths map[string]string, base string) template.JS {
	views := make([]itemJSONView, 0, len(items))
	for _, it := range items {
		v := itemJSONView{
			ID:          it.ID,
			Title:       it.DisplayTitle(),
			URL:         it.URL,
			Store:       it.StoreLabel,
			StoreHref:   joinBase(base, storePathFor(it, storePaths)),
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
