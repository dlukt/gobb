package storetest

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

// SearchFactory creates a fresh migrated store with two existing users.
type SearchFactory func(t *testing.T) (store.Store, string, string)

// RunSearch executes shared full-text search store tests.
func RunSearch(t *testing.T, factory SearchFactory) {
	t.Helper()
	ctx := context.Background()
	s, author1, author2 := factory(t)
	t0 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	t2 := t0.Add(2 * time.Minute)

	category, err := s.CreateCategory(ctx, store.Category{
		Title: "Search Category", Slug: "search-category", IsVisible: true, Position: 0,
		CreatedAt: t0, UpdatedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	createForum := func(title, slug string, position int64) store.Forum {
		t.Helper()
		board, err := s.CreateForum(ctx, store.Forum{
			CategoryID: category.ID, Title: title, Slug: slug, Position: position,
			CreatedAt: t0, UpdatedAt: t0,
		})
		if err != nil {
			t.Fatal(err)
		}
		return board
	}
	public := createForum("Public Search", "public-search", 0)
	private := createForum("Private Search", "private-search", 1)

	createTopic := func(title, slug string, board store.Forum, author string, at time.Time) store.Topic {
		t.Helper()
		topic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: board.ID, AuthorUserID: author, Title: title, Slug: slug,
			NextPostNumber: 2, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		return topic
	}
	createPost := func(topic store.Topic, board store.Forum, author string, number int64, body string, at time.Time, deletedAt *time.Time) store.Post {
		t.Helper()
		post, err := s.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: board.ID, AuthorUserID: author, PostNumber: number,
			BodyMD: body, BodyHTML: "<p>" + body + "</p>", DeletedAt: deletedAt,
			CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		return post
	}

	topicPublic1 := createTopic("Quantum Title", "quantum-title", public, author1, t0)
	topicPublic2 := createTopic("Cooking Guide", "cooking-guide", public, author2, t1)
	topicPrivate := createTopic("Quantum Private", "quantum-private", private, author1, t2)
	topicDeleted := createTopic("Quantum Deleted Topic", "quantum-deleted-topic", public, author1, t2)

	postPublic1 := createPost(topicPublic1, public, author1, 1, "alpha body", t0, nil)
	postPublic2 := createPost(topicPublic2, public, author2, 1, "quantum body content", t1, nil)
	postPrivate := createPost(topicPrivate, private, author1, 1, "private content", t2, nil)
	deletedAt := t1
	postDeleted := createPost(topicPublic1, public, author2, 2, "quantum deleted post", t1, &deletedAt)
	postDeletedTopic := createPost(topicDeleted, public, author1, 1, "quantum deleted topic body", t2, nil)
	if _, err := s.SoftDeleteTopic(ctx, topicDeleted.ID, author1, t2); err != nil {
		t.Fatal(err)
	}

	upsert := func(post store.Post, title, body string) {
		t.Helper()
		if err := s.UpsertPostSearch(ctx, store.PostSearchDocument{
			PostID: post.ID, TopicID: post.TopicID, ForumID: post.ForumID, Title: title, Body: body,
		}); err != nil {
			t.Fatal(err)
		}
	}
	upsert(postPublic1, "Quantum Title", "alpha body")
	upsert(postPublic2, "Cooking Guide", "quantum body content")
	upsert(postPrivate, "Quantum Private", "private content")
	upsert(postDeleted, "Quantum Title", "quantum deleted post")
	upsert(postDeletedTopic, "Quantum Deleted Topic", "quantum deleted topic body")

	search := func(filter store.PostSearchFilter) ([]store.PostSearchResult, int64) {
		t.Helper()
		results, total, err := s.SearchPosts(ctx, filter)
		if err != nil {
			t.Fatalf("SearchPosts(%+v): %v", filter, err)
		}
		return results, total
	}
	ids := func(results []store.PostSearchResult) map[int64]bool {
		set := make(map[int64]bool, len(results))
		for _, result := range results {
			set[result.PostID] = true
		}
		return set
	}

	bothForums := []int64{public.ID, private.ID}
	results, total := search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, Sort: "relevance", Limit: 10,
	})
	if total != 3 || len(results) != 3 {
		t.Fatalf("quantum search total=%d results=%+v, want 3", total, results)
	}
	got := ids(results)
	if !got[postPublic1.ID] || !got[postPublic2.ID] || !got[postPrivate.ID] {
		t.Fatalf("quantum result IDs = %v", got)
	}
	if got[postDeleted.ID] || got[postDeletedTopic.ID] {
		t.Fatalf("search leaked deleted post/topic: %v", got)
	}
	if results[len(results)-1].PostID != postPublic2.ID {
		t.Fatalf("relevance ordering = %+v, want body-only match last", results)
	}
	first := results[0]
	if first.TopicTitle == "" || first.TopicSlug == "" || first.ForumTitle == "" || first.ForumSlug == "" ||
		first.CategoryTitle != "Search Category" || first.CategorySlug != "search-category" ||
		first.AuthorUserID == "" || first.BodyMD == "" || first.PostNumber != 1 ||
		first.CreatedAt.IsZero() {
		t.Fatalf("search result context missing: %+v", first)
	}

	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: []int64{public.ID}, Sort: "relevance", Limit: 10,
	})
	if total != 2 || len(results) != 2 {
		t.Fatalf("public forum search total=%d results=%+v", total, results)
	}
	got = ids(results)
	if !got[postPublic1.ID] || !got[postPublic2.ID] || got[postPrivate.ID] {
		t.Fatalf("public forum result IDs = %v", got)
	}
	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: []int64{private.ID}, Sort: "relevance", Limit: 10,
	})
	if total != 1 || len(results) != 1 || results[0].PostID != postPrivate.ID {
		t.Fatalf("private forum search = %+v total=%d", results, total)
	}
	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, AuthorUserID: author2, Sort: "relevance", Limit: 10,
	})
	if total != 1 || len(results) != 1 || results[0].PostID != postPublic2.ID {
		t.Fatalf("author filter search = %+v total=%d", results, total)
	}
	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: []int64{public.ID}, AuthorUserID: author1, Sort: "relevance", Limit: 10,
	})
	if total != 1 || len(results) != 1 || results[0].PostID != postPublic1.ID {
		t.Fatalf("author+forum filter search = %+v total=%d", results, total)
	}
	_, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, AuthorUserID: "00000000-0000-0000-0000-000000000000", Limit: 10,
	})
	if total != 0 {
		t.Fatalf("unknown author total = %d, want 0", total)
	}

	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, Sort: "recent", Limit: 10,
	})
	if total != 3 || len(results) != 3 {
		t.Fatalf("recent search total=%d results=%+v", total, results)
	}
	if results[0].PostID != postPrivate.ID || results[1].PostID != postPublic2.ID || results[2].PostID != postPublic1.ID {
		t.Fatalf("recent ordering = %+v", results)
	}
	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, Sort: "recent", Limit: 1, Offset: 1,
	})
	if total != 3 || len(results) != 1 || results[0].PostID != postPublic2.ID {
		t.Fatalf("paginated search = %+v total=%d", results, total)
	}

	results, total = search(store.PostSearchFilter{
		Query: `"body content"`, ForumIDs: bothForums, Limit: 10,
	})
	if total != 1 || len(results) != 1 || results[0].PostID != postPublic2.ID {
		t.Fatalf("phrase search = %+v total=%d", results, total)
	}
	results, total = search(store.PostSearchFilter{
		Query: "cooking OR alpha", ForumIDs: []int64{public.ID}, Limit: 10,
	})
	if total != 2 || len(results) != 2 {
		t.Fatalf("OR search = %+v total=%d", results, total)
	}
	results, total = search(store.PostSearchFilter{
		Query: "***", ForumIDs: bothForums, Limit: 10,
	})
	if total != 0 || len(results) != 0 {
		t.Fatalf("punctuation search = %+v total=%d, want empty", results, total)
	}

	if err := s.DeletePostSearch(ctx, postPublic2.ID); err != nil {
		t.Fatal(err)
	}
	_, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: []int64{public.ID}, Limit: 10,
	})
	if total != 1 {
		t.Fatalf("after DeletePostSearch total = %d, want 1", total)
	}
	upsert(postPublic2, "Cooking Guide", "quantum body content")

	if err := s.UpdatePostsForumByTopic(ctx, topicPublic1.ID, private.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePostSearchForumByTopic(ctx, topicPublic1.ID, private.ID); err != nil {
		t.Fatal(err)
	}
	_, total = search(store.PostSearchFilter{
		Query: "alpha", ForumIDs: []int64{public.ID}, Limit: 10,
	})
	if total != 0 {
		t.Fatalf("moved topic still found in source forum: %d", total)
	}
	results, total = search(store.PostSearchFilter{
		Query: "alpha", ForumIDs: []int64{private.ID}, Limit: 10,
	})
	if total != 1 || len(results) != 1 || results[0].PostID != postPublic1.ID {
		t.Fatalf("moved topic search in destination = %+v total=%d", results, total)
	}

	if _, _, err := s.SearchPosts(ctx, store.PostSearchFilter{Query: "quantum", ForumIDs: bothForums, Limit: -1}); !errors.Is(err, store.ErrInvalidPagination) {
		t.Fatalf("negative limit error = %v, want ErrInvalidPagination", err)
	}
	if _, _, err := s.SearchPosts(ctx, store.PostSearchFilter{Query: "quantum", ForumIDs: bothForums, Limit: 10, Offset: -1}); !errors.Is(err, store.ErrInvalidPagination) {
		t.Fatalf("negative offset error = %v, want ErrInvalidPagination", err)
	}
	if results, total, err := s.SearchPosts(ctx, store.PostSearchFilter{Query: "quantum", ForumIDs: bothForums, Limit: 0}); err != nil || total != 0 || len(results) != 0 {
		t.Fatalf("zero limit = %+v total=%d err=%v", results, total, err)
	}
	if results, total, err := s.SearchPosts(ctx, store.PostSearchFilter{Query: "quantum", ForumIDs: nil, Limit: 10}); err != nil || total != 0 || len(results) != 0 {
		t.Fatalf("empty forums = %+v total=%d err=%v", results, total, err)
	}

	sources, err := s.ListPostSearchSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sourceIDs := make(map[int64]bool, len(sources))
	for _, source := range sources {
		sourceIDs[source.PostID] = true
	}
	if len(sources) != 4 || !sourceIDs[postPublic1.ID] || !sourceIDs[postPublic2.ID] ||
		!sourceIDs[postPrivate.ID] || !sourceIDs[postDeletedTopic.ID] || sourceIDs[postDeleted.ID] {
		t.Fatalf("ListPostSearchSources = %+v", sources)
	}
	if err := s.ClearPostSearch(ctx); err != nil {
		t.Fatal(err)
	}
	results, total = search(store.PostSearchFilter{
		Query: "quantum", ForumIDs: bothForums, Limit: 10,
	})
	if total != 0 || len(results) != 0 {
		t.Fatalf("after ClearPostSearch = %+v total=%d", results, total)
	}

	syntaxTopic := createTopic("Search syntax", "search-syntax", public, author1, t0)
	bodies := []string{
		"penguins",
		"penguins and puffins",
		"seals",
		"coral reef",
		"coral deep reef",
		"tidal pool",
		"tidal shallow pool",
		"tidal pool near nesting gulls",
		"coral reef near nesting gulls",
		"coral reef near nesting wild gulls",
		"otters kelp",
		"otters reeds",
		"heron reeds",
		"heron kelp",
		"whales surf",
		"whales waves",
		"otters kelp plastic",
		"heron reeds noise",
		`canary's \perch`,
	}
	syntaxPosts := make(map[string]int64, len(bodies))
	for i, body := range bodies {
		post := createPost(syntaxTopic, public, author1, int64(i+1), body, t0, nil)
		upsert(post, syntaxTopic.Title, body)
		syntaxPosts[body] = post.ID
	}
	for _, tc := range []struct {
		name  string
		query string
		want  []string
	}{
		{
			name:  "global exclusion",
			query: `penguins OR seals -puffins`,
			want:  []string{"penguins", "seals"},
		},
		{
			name:  "quoted phrases",
			query: `"coral reef" OR "tidal pool"`,
			want:  []string{"coral reef", "tidal pool", "tidal pool near nesting gulls", "coral reef near nesting gulls", "coral reef near nesting wild gulls"},
		},
		{
			name:  "excluded phrase",
			query: `"coral reef" OR "tidal pool" -"nesting gulls"`,
			want:  []string{"coral reef", "tidal pool", "coral reef near nesting wild gulls"},
		},
		{
			name:  "AND before OR",
			query: `otters kelp OR heron AND reeds or whales surf`,
			want:  []string{"otters kelp", "heron reeds", "whales surf", "otters kelp plastic", "heron reeds noise"},
		},
		{
			name:  "multiple global exclusions",
			query: `otters kelp OR heron reeds OR whales surf -plastic -noise`,
			want:  []string{"otters kelp", "heron reeds", "whales surf"},
		},
		{
			name:  "quoted punctuation",
			query: `"canary's \perch"`,
			want:  []string{`canary's \perch`},
		},
		{
			name:  "no positive terms",
			query: `-penguins OR -seals`,
		},
		{
			name:  "positive stop word",
			query: `the -puffins`,
		},
		{
			name:  "searchable branch with a stop word",
			query: `the OR seals -puffins`,
			want:  []string{"seals"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make(map[int64]bool, len(tc.want))
			for _, body := range tc.want {
				want[syntaxPosts[body]] = true
			}
			for _, sort := range []string{"relevance", "recent"} {
				results, total, err := s.SearchPosts(ctx, store.PostSearchFilter{
					Query: tc.query, ForumIDs: []int64{public.ID}, Sort: sort, Limit: int64(len(bodies)),
				})
				if err != nil {
					t.Fatalf("%s search for %q: %v", sort, tc.query, err)
				}
				if got := ids(results); total != int64(len(want)) || len(results) != len(want) || !maps.Equal(got, want) {
					t.Errorf("%s search for %q returned total %d, IDs %v, want %v", sort, tc.query, total, got, want)
				}
			}
		})
	}
}
