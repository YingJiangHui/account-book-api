package llm

import "testing"

func TestSanitizeOverlayExplore(t *testing.T) {
	tags := &Catalog{
		MainTags:    []Tag{{ID: "food", Name: "食"}, {ID: "探索", Name: "探索"}},
		ExploreTags: []Tag{{ID: "fun", Text: "娱乐", Parent: "探索"}},
		IncomeTags:  []Tag{{ID: "salary", Text: "工资"}},
	}
	item := ExtractItem{Category: "-", ExploreID: "fun"}
	got := SanitizeItem(item, tags)
	if got.ExploreID != "" {
		t.Fatalf("explore should move to overlay, got %q", got.ExploreID)
	}
	if got.OverlayExploreID != "fun" {
		t.Fatalf("overlay = %q", got.OverlayExploreID)
	}
}

func TestSanitizeUnknownTagCleared(t *testing.T) {
	tags := &Catalog{MainTags: []Tag{{ID: "food", Name: "食"}}}
	item := ExtractItem{Category: "-", Base: "invented", ExploreID: "nope"}
	got := SanitizeItem(item, tags)
	if got.Base != "" || got.ExploreID != "" {
		t.Fatalf("unknown ids should be cleared: %+v", got)
	}
}
