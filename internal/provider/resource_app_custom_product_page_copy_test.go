package provider

import "testing"

func TestKeywordDelta(t *testing.T) {
	got := keywordDelta([]string{"塔", "abc", "abc", "x"}, []string{"x"})
	if len(got) != 2 || got[0].ID != "abc" || got[1].ID != "塔" || got[1].Type != "appKeywords" {
		t.Fatal(got)
	}
	if len(keywordDelta([]string{"a"}, []string{"a"})) != 0 {
		t.Fatal("unchanged keyword")
	}
}
func TestCoverOrder(t *testing.T) {
	for _, rows := range [][]screenshotPlacement{{{ID: "a"}, {ID: "b"}}, {{ID: "a"}, {ID: "c"}, {ID: "b"}}} {
		got := coverOrder("c", rows).Data
		if len(got) != 3 || got[0].ID != "c" || got[1].ID != "a" || got[2].ID != "b" {
			t.Fatal(got)
		}
	}
}
