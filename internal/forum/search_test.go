package forum_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestSearchLifecycleFiltersBoundsAndXSS(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		guest := fx.Viewers["guest"]
		general := fx.Forums["general"]
		private := addWriteForum(t, fx, "Search Private", "search-private", false)

		created, err := svc.CreateTopic(ctx, alice, general.ID, "Zephyr Quasar Intro", "Aurora body cobra")
		if err != nil {
			t.Fatalf("CreateTopic: %v", err)
		}
		page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "zephyr"})
		if err != nil {
			t.Fatalf("guest search: %v", err)
		}
		if page.Total != 1 || len(page.Results) != 1 {
			t.Fatalf("zephyr search = %+v", page)
		}
		result := page.Results[0]
		if result.PostID != created.Post.ID || result.TopicTitle != "Zephyr Quasar Intro" ||
			result.ForumTitle != general.Title || result.CategoryTitle != fx.Categories["general"].Title ||
			result.Author.Username != "alice" || result.TopicSlug == "" || result.ForumSlug == "" {
			t.Fatalf("zephyr result = %+v", result)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "aurora"})
		if err != nil {
			t.Fatalf("excerpt search: %v", err)
		}
		if len(page.Results) != 1 || !strings.Contains(page.Results[0].ExcerptHTML, "<mark>Aurora</mark>") {
			t.Fatalf("aurora excerpt = %+v", page.Results)
		}

		// Editing a post updates the transactional search index.
		if _, err := svc.EditPost(ctx, alice, created.Post.ID, "Aurora body emerald <script>alert(1)</script> xssmarker", ""); err != nil {
			t.Fatalf("EditPost: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "cobra"}); err != nil || page.Total != 0 {
			t.Fatalf("old body term after edit = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "emerald"})
		if err != nil || page.Total != 1 {
			t.Fatalf("new body term after edit = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "xssmarker"})
		if err != nil || page.Total != 1 {
			t.Fatalf("xss marker search = %+v, %v", page, err)
		}
		if strings.Contains(page.Results[0].ExcerptHTML, "<script") ||
			!strings.Contains(page.Results[0].ExcerptHTML, "<mark>xssmarker</mark>") {
			t.Fatalf("unsafe excerpt = %q", page.Results[0].ExcerptHTML)
		}

		// Reply delete/restore and moderator delete/restore maintain the index.
		reply, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Nebula obsidian token", nil)
		if err != nil {
			t.Fatalf("CreateReply: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 1 {
			t.Fatalf("reply search = %+v, %v", page, err)
		}
		if _, err := svc.DeletePost(ctx, bob, reply.Post.ID); err != nil {
			t.Fatalf("DeletePost reply: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 0 {
			t.Fatalf("deleted reply search = %+v, %v", page, err)
		}
		if _, err := svc.ModerateRestorePost(ctx, admin, reply.Post.ID); err != nil {
			t.Fatalf("ModerateRestorePost: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 1 {
			t.Fatalf("restored reply search = %+v, %v", page, err)
		}
		if _, err := svc.ModerateDeletePost(ctx, admin, reply.Post.ID); err != nil {
			t.Fatalf("ModerateDeletePost: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 0 {
			t.Fatalf("moderator deleted reply search = %+v, %v", page, err)
		}
		if _, err := svc.ModerateRestorePost(ctx, admin, reply.Post.ID); err != nil {
			t.Fatalf("second ModerateRestorePost: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 1 {
			t.Fatalf("second restored reply search = %+v, %v", page, err)
		}

		// Deleting and restoring a topic hides and restores its posts.
		if _, err := svc.DeleteTopic(ctx, admin, created.Topic.ID); err != nil {
			t.Fatalf("DeleteTopic: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "emerald"}); err != nil || page.Total != 0 {
			t.Fatalf("deleted topic search = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 0 {
			t.Fatalf("reply in deleted topic search = %+v, %v", page, err)
		}
		if _, err := svc.RestoreTopic(ctx, admin, created.Topic.ID); err != nil {
			t.Fatalf("RestoreTopic: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "emerald"}); err != nil || page.Total != 1 {
			t.Fatalf("restored topic search = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "obsidian"}); err != nil || page.Total != 1 {
			t.Fatalf("restored topic reply search = %+v, %v", page, err)
		}

		// Private forums are visibility-filtered, including explicit forum filters.
		privateTopic, err := svc.CreateTopic(ctx, alice, private.ID, "Secret Quartz", "Hidden gemstone")
		if err != nil {
			t.Fatalf("CreateTopic private: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "quartz"}); err != nil || page.Total != 0 {
			t.Fatalf("guest private search = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, alice, forum.SearchInput{Query: "quartz"}); err != nil || page.Total != 1 || page.Results[0].TopicID != privateTopic.Topic.ID {
			t.Fatalf("registered private search = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, admin, forum.SearchInput{Query: "quartz"}); err != nil || page.Total != 1 {
			t.Fatalf("admin private search = %+v, %v", page, err)
		}
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: "quartz", ForumID: private.ID}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest private forum filter error = %v, want ErrNotFound", err)
		}
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: "quartz", ForumID: fx.Forums["hidden"].ID}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest hidden category forum filter error = %v, want ErrNotFound", err)
		}
		page, err = svc.Search(ctx, alice, forum.SearchInput{Query: "quartz", ForumID: private.ID})
		if err != nil || page.Total != 1 || page.SelectedForum == nil || page.SelectedForum.ID != private.ID {
			t.Fatalf("alice private forum filter = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, alice, forum.SearchInput{Query: "quartz", ForumID: general.ID}); err != nil || page.Total != 0 {
			t.Fatalf("wrong forum filter = %+v, %v", page, err)
		}

		// Author filters accept usernames (with or without @) and user IDs.
		firstSolstice, err := svc.CreateTopic(ctx, bob, general.ID, "Solstice One", "First solstice")
		if err != nil {
			t.Fatalf("CreateTopic solstice one: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
		secondSolstice, err := svc.CreateTopic(ctx, alice, general.ID, "Solstice Two", "Second solstice")
		if err != nil {
			t.Fatalf("CreateTopic solstice two: %v", err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Author: "bob"})
		if err != nil || page.Total != 1 || page.Results[0].PostID != firstSolstice.Post.ID {
			t.Fatalf("author username search = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Author: "@alice"})
		if err != nil || page.Total != 1 || page.Results[0].PostID != secondSolstice.Post.ID {
			t.Fatalf("author @username search = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Author: fx.Users["bob"].ID})
		if err != nil || page.Total != 1 || page.Results[0].PostID != firstSolstice.Post.ID {
			t.Fatalf("author ID search = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Author: "nobody"}); err != nil || page.Total != 0 {
			t.Fatalf("unknown author search = %+v, %v", page, err)
		}

		// Pagination and sort mode use configured result size.
		if err := fx.Store.SetSetting(ctx, "search.results_per_page", "1"); err != nil {
			t.Fatal(err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Sort: "recent", Page: 1})
		if err != nil || page.Total != 2 || len(page.Results) != 1 || page.Results[0].PostID != secondSolstice.Post.ID || page.TotalPages != 2 {
			t.Fatalf("recent page 1 = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Sort: "recent", Page: 2})
		if err != nil || len(page.Results) != 1 || page.Results[0].PostID != firstSolstice.Post.ID {
			t.Fatalf("recent page 2 = %+v, %v", page, err)
		}
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: "solstice", Sort: "recent", Page: 3}); !errors.Is(err, forum.ErrPageOutOfRange) {
			t.Fatalf("search page 3 error = %v, want ErrPageOutOfRange", err)
		}
		if err := fx.Store.SetSetting(ctx, "search.results_per_page", "20"); err != nil {
			t.Fatal(err)
		}

		// Query syntax is bounded and malformed FTS syntax does not error.
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: "ab"}); err == nil || validationFieldForTest(err) != "q" {
			t.Fatalf("short query error = %v", err)
		}
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: strings.Repeat("z", 201)}); err == nil || validationFieldForTest(err) != "q" {
			t.Fatalf("oversized query error = %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "***"}); err != nil || page.Total != 0 {
			t.Fatalf("punctuation query = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: `"unterminated OR (`}); err != nil {
			t.Fatalf("malformed FTS query errored: %v", err)
		} else if page.Total != 0 {
			t.Fatalf("malformed syntax page = %+v", page)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "zephyr OR solstice"})
		if err != nil || page.Total != 4 {
			t.Fatalf("OR query = %+v, %v", page, err)
		}

		// Search index rebuild repopulates cleared data and records deleted posts.
		deletedTopic, err := svc.CreateTopic(ctx, alice, general.ID, "Rebuild Deleted", "rebuilddeletedtoken")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.DeletePost(ctx, alice, deletedTopic.Post.ID); err != nil {
			t.Fatal(err)
		}
		if err := fx.Store.ClearPostSearch(ctx); err != nil {
			t.Fatal(err)
		}
		if page, err := svc.Search(ctx, admin, forum.SearchInput{Query: "solstice"}); err != nil || page.Total != 0 {
			t.Fatalf("search after clear = %+v, %v", page, err)
		}
		count, err := svc.RebuildSearchIndex(ctx)
		if err != nil || count == 0 {
			t.Fatalf("RebuildSearchIndex = %d, %v", count, err)
		}
		if page, err := svc.Search(ctx, admin, forum.SearchInput{Query: "solstice"}); err != nil || page.Total != 2 {
			t.Fatalf("search after rebuild = %+v, %v", page, err)
		}
		if page, err := svc.Search(ctx, admin, forum.SearchInput{Query: "rebuilddeletedtoken"}); err != nil || page.Total != 0 {
			t.Fatalf("deleted post after rebuild = %+v, %v", page, err)
		}

		// The global search permission is required.
		if err := fx.Store.DeleteGlobalPermissions(ctx, fx.Groups["guests"].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Search(ctx, guest, forum.SearchInput{Query: "solstice"}); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("search without global permission error = %v, want ErrForbidden", err)
		}
	})
}

func TestSearchIndexTracksMoveSplitAndMerge(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		guest := fx.Viewers["guest"]
		general := fx.Forums["general"]
		private := addWriteForum(t, fx, "Search Placement Private", "search-placement-private", false)

		source, err := svc.CreateTopic(ctx, alice, general.ID, "Merge Source Alpha", "sourcealpha unique")
		if err != nil {
			t.Fatal(err)
		}
		target, err := svc.CreateTopic(ctx, bob, general.ID, "Merge Target Beta", "targetbeta unique")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, bob, source.Topic.ID, "movedreplytoken split", nil)
		if err != nil {
			t.Fatal(err)
		}
		split, err := svc.SplitTopic(ctx, admin, source.Topic.ID, "Split New Gamma", general.ID, []int64{reply.Post.ID})
		if err != nil {
			t.Fatalf("SplitTopic: %v", err)
		}
		page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "movedreplytoken"})
		if err != nil || page.Total != 1 {
			t.Fatalf("split search = %+v, %v", page, err)
		}
		if page.Results[0].TopicID != split.NewTopic.ID || page.Results[0].TopicTitle != "Split New Gamma" {
			t.Fatalf("split result = %+v", page.Results[0])
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "Gamma"})
		if err != nil || page.Total != 1 || page.Results[0].PostID != reply.Post.ID {
			t.Fatalf("split title index = %+v, %v", page, err)
		}

		if _, err := svc.MoveTopic(ctx, admin, split.NewTopic.ID, private.ID); err != nil {
			t.Fatalf("MoveTopic: %v", err)
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "movedreplytoken"}); err != nil || page.Total != 0 {
			t.Fatalf("guest moved split search = %+v, %v", page, err)
		}
		page, err = svc.Search(ctx, alice, forum.SearchInput{Query: "movedreplytoken"})
		if err != nil || page.Total != 1 || page.Results[0].ForumID != private.ID || page.Results[0].ForumTitle != "Search Placement Private" {
			t.Fatalf("registered moved split search = %+v, %v", page, err)
		}

		if _, err := svc.MergeTopic(ctx, admin, source.Topic.ID, target.Topic.ID); err != nil {
			t.Fatalf("MergeTopic: %v", err)
		}
		page, err = svc.Search(ctx, guest, forum.SearchInput{Query: "sourcealpha"})
		if err != nil || page.Total != 1 {
			t.Fatalf("merged source search = %+v, %v", page, err)
		}
		if page.Results[0].TopicID != target.Topic.ID || page.Results[0].TopicTitle != "Merge Target Beta" {
			t.Fatalf("merged source result = %+v", page.Results[0])
		}
		if page, err := svc.Search(ctx, guest, forum.SearchInput{Query: "targetbeta"}); err != nil || page.Total != 1 {
			t.Fatalf("merged target search = %+v, %v", page, err)
		}
	})
}

func validationFieldForTest(err error) string {
	var validation *forum.ValidationError
	if errors.As(err, &validation) {
		return validation.Field
	}
	return ""
}
