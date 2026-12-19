package forum

import (
	"testing"

	"github.com/dlukt/gobb/internal/store"
)

func TestRankTitleUsesHighestMetThreshold(t *testing.T) {
	ranks := []store.Rank{
		{ID: 1, Title: "New Member", MinPosts: 0},
		{ID: 2, Title: "Junior Member", MinPosts: 25},
		{ID: 3, Title: "Member", MinPosts: 100},
		{ID: 4, Title: "Member Alt", MinPosts: 100},
	}
	cases := []struct {
		posts int64
		want  string
	}{
		{-1, ""},
		{0, "New Member"},
		{24, "New Member"},
		{25, "Junior Member"},
		{99, "Junior Member"},
		{100, "Member Alt"},
		{5000, "Member Alt"},
	}
	for _, tc := range cases {
		if got := RankTitle(ranks, tc.posts); got != tc.want {
			t.Errorf("RankTitle(%d) = %q, want %q", tc.posts, got, tc.want)
		}
	}
	if got := RankTitle(nil, 100); got != "" {
		t.Errorf("RankTitle(nil) = %q, want empty", got)
	}
}
