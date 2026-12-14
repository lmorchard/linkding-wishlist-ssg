package render

import (
	"fmt"
	"sort"
	"time"

	"github.com/lmorchard/linkding-wishlist-ssg/internal/model"
)

const (
	// DefaultCollapseThreshold is the minimum run length worth collapsing.
	// Zero disables collapsing entirely: every run renders expanded, which is
	// the shipped default. The mechanism is kept because a future import could
	// produce dense single-day runs where folding genuinely helps.
	DefaultCollapseThreshold = 0

	dayLayout = "January 2, 2006"
)

// dayView is one day heading and its runs, newest day first.
type dayView struct {
	Label string
	Runs  []runView
}

// runView is one consecutive group of items from the same store within a day.
type runView struct {
	StoreLabel string
	StoreHref  string
	Count      int
	CountLabel string
	RangeLabel string
	Collapsed  bool
	Cards      []cardView
}

// linkView is a labelled link in page chrome, such as a header link.
type linkView struct {
	Label string
	Href  string
}

// buildDays orders items newest first, groups them by UTC calendar day, and
// groups same-store runs within each day.
func buildDays(items []model.Item, base string, collapseAt int) []dayView {
	ordered := chronological(items)
	days := make([]dayView, 0)
	for start := 0; start < len(ordered); {
		day := ordered[start].AddedAt.UTC().Format("2006-01-02")
		end := start
		for end < len(ordered) && ordered[end].AddedAt.UTC().Format("2006-01-02") == day {
			end++
		}
		days = append(days, dayView{
			Label: ordered[start].AddedAt.UTC().Format(dayLayout),
			Runs:  buildRuns(ordered[start:end], base, collapseAt),
		})
		start = end
	}
	return days
}

// buildRuns groups consecutive items sharing a store key. The caller has
// already restricted the items to one day. collapseAt of zero renders every run
// expanded.
func buildRuns(items []model.Item, base string, collapseAt int) []runView {
	runs := make([]runView, 0)
	for start := 0; start < len(items); {
		end := start + 1
		for end < len(items) && items[end].StoreKey == items[start].StoreKey {
			end++
		}
		run := items[start:end]

		label := run[0].StoreLabel
		if label == "" {
			label = run[0].StoreKey
		}
		runs = append(runs, runView{
			StoreLabel: label,
			StoreHref:  joinBase(base, storeHref),
			Count:      len(run),
			CountLabel: countLabel(len(run)),
			RangeLabel: dateRangeLabel(run[len(run)-1].AddedAt, run[0].AddedAt),
			Collapsed:  collapseAt > 0 && len(run) >= collapseAt,
			Cards:      cardsFor(run, base),
		})
		start = end
	}
	return runs
}

// chronological returns a copy of items ordered by added_at descending, with
// item ID ascending as the deterministic tie-break.
func chronological(items []model.Item) []model.Item {
	ordered := append([]model.Item(nil), items...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].AddedAt.Equal(ordered[j].AddedAt) {
			return ordered[i].AddedAt.After(ordered[j].AddedAt)
		}
		return ordered[i].ID < ordered[j].ID
	})
	return ordered
}

func cardsFor(items []model.Item, base string) []cardView {
	cards := make([]cardView, 0, len(items))
	for _, item := range items {
		cards = append(cards, cardFor(item, base))
	}
	return cards
}

func countLabel(count int) string {
	if count == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", count)
}

// dateRangeLabel describes the oldest and newest added_at in a run. Runs stay
// inside one day, so the common result is a single date.
func dateRangeLabel(oldest, newest time.Time) string {
	o, n := oldest.UTC(), newest.UTC()
	if o.Format("2006-01-02") == n.Format("2006-01-02") {
		return n.Format(dayLayout)
	}
	return o.Format(dayLayout) + " – " + n.Format(dayLayout)
}

// The archive emitters (buildArchives, monthLabel, archiveYearPath,
// archiveMonthPath) and the stores index (buildStoreLinks) were retired in
// issue #25 along with the per-store, per-tag, and archive page emitters. The
// explorer's year and store filters cover the same ground client-side, over the
// full item set in #wishlist-data, and the store collections still reach the
// manifest through internal/manifest.

// storeHref is where a card's store label links. The per-store pages were
// retired, so a store label points at the front page: the explorer there
// expresses the same thing as a client-side filter, and a link to a deleted
// page would be a 404 in the no-JavaScript fallback.
const storeHref = "/"
