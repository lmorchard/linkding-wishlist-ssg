package render

import (
	"testing"
	"time"

	"github.com/lmorchard/linkding-wishlist-ssg/internal/model"
)

func streamItem(id, storeKey string, added time.Time) model.Item {
	return model.Item{
		ID:         id,
		URL:        "https://" + storeKey + "/" + id,
		StoreKey:   storeKey,
		StoreLabel: storeKey,
		AddedAt:    added,
	}
}

func TestChronologicalOrdersNewestFirst(t *testing.T) {
	base := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	items := []model.Item{
		streamItem("a", "one.example", base),
		streamItem("b", "two.example", base.Add(2*time.Hour)),
		streamItem("c", "three.example", base),
	}

	got := chronological(items)
	want := []string{"b", "a", "c"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("order[%d] = %q, want %q", i, got[i].ID, id)
		}
	}
}

func TestBuildRunsCollapsesAtThreshold(t *testing.T) {
	base := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		keys          []string
		wantCount     []int
		wantCollapsed []bool
	}{
		{
			name:          "one item stays open",
			keys:          []string{"a"},
			wantCount:     []int{1},
			wantCollapsed: []bool{false},
		},
		{
			name:          "two items stay open",
			keys:          []string{"a", "a"},
			wantCount:     []int{2},
			wantCollapsed: []bool{false},
		},
		{
			name:          "three items collapse",
			keys:          []string{"a", "a", "a"},
			wantCount:     []int{3},
			wantCollapsed: []bool{true},
		},
		{
			name:          "interleaved stores are separate runs",
			keys:          []string{"a", "a", "b", "a", "a"},
			wantCount:     []int{2, 1, 2},
			wantCollapsed: []bool{false, false, false},
		},
		{
			name:          "long run then short runs",
			keys:          []string{"a", "a", "a", "a", "b", "a", "a"},
			wantCount:     []int{4, 1, 2},
			wantCollapsed: []bool{true, false, false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := make([]model.Item, 0, len(tt.keys))
			for i, key := range tt.keys {
				items = append(items, streamItem(
					string(rune('a'+i)), key, base.Add(time.Duration(-i)*time.Minute)))
			}
			runs := buildRuns(items, "/", 3)
			if len(runs) != len(tt.wantCount) {
				t.Fatalf("runs = %d, want %d", len(runs), len(tt.wantCount))
			}
			for i, run := range runs {
				if run.Count != tt.wantCount[i] {
					t.Fatalf("run %d count = %d, want %d", i, run.Count, tt.wantCount[i])
				}
				if run.Collapsed != tt.wantCollapsed[i] {
					t.Fatalf("run %d collapsed = %v, want %v", i, run.Collapsed, tt.wantCollapsed[i])
				}
				if len(run.Cards) != run.Count {
					t.Fatalf("run %d cards = %d, want %d", i, len(run.Cards), run.Count)
				}
			}
		})
	}
}

func TestBuildDaysKeepsRunsInsideTheirDay(t *testing.T) {
	base := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	items := []model.Item{
		streamItem("a", "one.example", base),
		streamItem("b", "one.example", base.Add(-24*time.Hour)),
		streamItem("c", "one.example", base.Add(-48*time.Hour)),
	}

	days := buildDays(items, "/", 3)
	if len(days) != 3 {
		t.Fatalf("days = %d, want 3", len(days))
	}
	for i, day := range days {
		if len(day.Runs) != 1 || day.Runs[0].Count != 1 || day.Runs[0].Collapsed {
			t.Fatalf("day %d runs = %#v, want one open single-item run", i, day.Runs)
		}
	}
}

func TestBuildDaysSkipsEmptyDays(t *testing.T) {
	items := []model.Item{
		streamItem("a", "one.example", time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)),
		streamItem("b", "one.example", time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)),
	}

	days := buildDays(items, "/", 3)
	if len(days) != 2 {
		t.Fatalf("days = %d, want 2", len(days))
	}
	if days[0].Label != "November 24, 2026" || days[1].Label != "November 20, 2026" {
		t.Fatalf("labels = %q, %q", days[0].Label, days[1].Label)
	}
}

func TestDateRangeLabel(t *testing.T) {
	tests := []struct {
		name   string
		oldest time.Time
		newest time.Time
		want   string
	}{
		{
			name:   "same day",
			oldest: time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC),
			newest: time.Date(2026, 11, 24, 17, 0, 0, 0, time.UTC),
			want:   "November 24, 2026",
		},
		{
			name:   "different days",
			oldest: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
			newest: time.Date(2026, 11, 24, 17, 0, 0, 0, time.UTC),
			want:   "November 1, 2026 – November 24, 2026",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := dateRangeLabel(tt.oldest, tt.newest); got != tt.want {
				t.Fatalf("label = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestBuildArchivesGroupsNewestFirst and
// TestBuildStoreLinksOrdersByCountThenLabel were removed with the archive and
// stores-index emitters in issue #25.
