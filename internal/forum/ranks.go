package forum

import "github.com/dlukt/gobb/internal/store"

// RankTitle returns the title of the highest rank whose minimum post count is
// met by postCount. Ties on the threshold choose the highest rank ID so the
// result is deterministic.
func RankTitle(ranks []store.Rank, postCount int64) string {
	title := ""
	bestMin := int64(-1)
	bestID := int64(-1)
	for _, rank := range ranks {
		if postCount < rank.MinPosts {
			continue
		}
		if rank.MinPosts > bestMin || (rank.MinPosts == bestMin && rank.ID > bestID) {
			title = rank.Title
			bestMin = rank.MinPosts
			bestID = rank.ID
		}
	}
	return title
}
