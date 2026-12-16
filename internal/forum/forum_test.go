package forum_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestForumAuthorizationSQLite(t *testing.T) {
	testForumAuthorization(t, testdb.NewSQLite(t))
}

func TestForumAuthorizationPostgres(t *testing.T) {
	testForumAuthorization(t, testdb.NewPostgres(t))
}

type forumFixture struct {
	store            store.Store
	service          *forum.Service
	authorizer       *forum.Authorizer
	viewers          map[string]*appauth.Viewer
	categories       map[string]store.Category
	forums           map[string]store.Forum
	topics           map[string]store.Topic
	posts            map[string]store.Post
	deletedPost      store.Post
	deletedTopicPost store.Post
}

func newForumFixture(t *testing.T, h *testdb.Harness) *forumFixture {
	t.Helper()
	ctx := context.Background()
	var st store.Store
	switch h.Config.DatabaseDriver {
	case "sqlite":
		st = sqlitestore.New(h.DB.SQLite)
	case "postgres":
		st = postgresstore.New(h.DB.Postgres)
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("seed.Apply: %v", err)
	}

	mustGroup := func(slug string) store.Group {
		t.Helper()
		group, err := st.GetGroupBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("GetGroupBySlug(%q): %v", slug, err)
		}
		return group
	}
	guests := mustGroup("guests")
	registered := mustGroup("registered")
	moderators := mustGroup("moderators")
	contributors, err := st.EnsureGroup(ctx, store.GroupSeed{
		Name:        "Contributors",
		Slug:        "contributors",
		Description: "Custom contributor group",
	})
	if err != nil {
		t.Fatalf("EnsureGroup contributors: %v", err)
	}

	registerUser := func(username string) string {
		t.Helper()
		result, err := h.Auth.Register(ctx, core.RegisterCommand{
			Email:    username + "@example.com",
			Username: username,
			Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatalf("Register(%q): %v", username, err)
		}
		return string(result.User.ID)
	}
	registeredUserID := h.UserID
	customUserID := registerUser("customuser")
	moderatorUserID := registerUser("moderatoruser")
	adminUserID := registerUser("adminuser")
	plainUserID := registerUser("plainuser")

	if err := st.EnsureUserGroup(ctx, registeredUserID, registered.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, customUserID, registered.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, customUserID, contributors.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, moderatorUserID, registered.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, moderatorUserID, moderators.ID); err != nil {
		t.Fatal(err)
	}

	viewer := func(userID string, role core.Role) *appauth.Viewer {
		return &appauth.Viewer{User: &core.UserPublic{
			ID:       core.ID(userID),
			Username: userID,
			Role:     role,
		}}
	}
	viewers := map[string]*appauth.Viewer{
		"guest":      {},
		"registered": viewer(registeredUserID, core.RoleUser),
		"custom":     viewer(customUserID, core.RoleUser),
		"moderator":  viewer(moderatorUserID, core.RoleUser),
		"plain":      viewer(plainUserID, core.RoleUser),
		"admin":      viewer(adminUserID, core.RoleAdmin),
	}

	createCategory := func(key, slug string, position int64, visible bool) store.Category {
		t.Helper()
		category, err := st.CreateCategory(ctx, store.Category{
			Title:     key,
			Slug:      slug,
			Position:  position,
			IsVisible: visible,
		})
		if err != nil {
			t.Fatalf("CreateCategory(%q): %v", slug, err)
		}
		return category
	}
	categories := map[string]store.Category{
		"general": createCategory("General", "general", 0, true),
		"hidden":  createCategory("Hidden", "hidden", 1, false),
	}

	forumPositions := map[string]int64{"public": 0, "private": 1, "staff": 2, "hidden": 0}
	createForum := func(key, slug string, categoryID int64) store.Forum {
		t.Helper()
		f, err := st.CreateForum(ctx, store.Forum{
			CategoryID: categoryID,
			Title:      key,
			Slug:       slug,
			Position:   forumPositions[key],
		})
		if err != nil {
			t.Fatalf("CreateForum(%q): %v", slug, err)
		}
		return f
	}
	forums := map[string]store.Forum{
		"public":  createForum("public", "public", categories["general"].ID),
		"private": createForum("private", "private", categories["general"].ID),
		"staff":   createForum("staff", "staff", categories["general"].ID),
		"hidden":  createForum("hidden", "hidden", categories["hidden"].ID),
	}

	allow := func(forumKey string, groupID int64, permissions ...forum.Permission) {
		t.Helper()
		for _, permission := range permissions {
			if err := st.EnsureForumPermission(ctx, forums[forumKey].ID, groupID, string(permission)); err != nil {
				t.Fatalf("EnsureForumPermission(%s, %d, %s): %v", forumKey, groupID, permission, err)
			}
		}
	}
	allow("public", guests.ID, forum.PermissionView)
	allow("hidden", guests.ID, forum.PermissionView)
	allow("public", registered.ID,
		forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach)
	allow("private", registered.ID, forum.PermissionView, forum.PermissionReply)
	allow("public", contributors.ID, forum.PermissionModerate)
	allow("private", contributors.ID, forum.PermissionPostTopic, forum.PermissionAttach)
	allow("staff", contributors.ID, forum.PermissionView, forum.PermissionReply, forum.PermissionModerate)
	allow("public", moderators.ID, forum.PermissionView, forum.PermissionModerate)
	allow("private", moderators.ID, forum.PermissionView, forum.PermissionModerate)

	topics := make(map[string]store.Topic)
	posts := make(map[string]store.Post)
	for key, f := range forums {
		topic, err := st.CreateTopic(ctx, store.Topic{
			ForumID:      f.ID,
			AuthorUserID: registeredUserID,
			Title:        "Topic in " + key,
			Slug:         "topic-" + key,
		})
		if err != nil {
			t.Fatalf("CreateTopic(%q): %v", key, err)
		}
		topics[key] = topic
		post, err := st.CreatePost(ctx, store.Post{
			TopicID:      topic.ID,
			ForumID:      f.ID,
			AuthorUserID: registeredUserID,
			PostNumber:   1,
			BodyMD:       "Body in " + key,
			BodyHTML:     "<p>Body in " + key + "</p>",
		})
		if err != nil {
			t.Fatalf("CreatePost(%q): %v", key, err)
		}
		posts[key] = post
	}
	deletedPost, err := st.CreatePost(ctx, store.Post{
		TopicID:      topics["public"].ID,
		ForumID:      forums["public"].ID,
		AuthorUserID: registeredUserID,
		PostNumber:   2,
		BodyMD:       "Deleted",
		BodyHTML:     "<p>Deleted</p>",
		DeletedAt:    ptrTime(topics["public"].CreatedAt),
	})
	if err != nil {
		t.Fatalf("CreatePost deleted: %v", err)
	}
	deletedTopic, err := st.CreateTopic(ctx, store.Topic{
		ForumID:      forums["public"].ID,
		AuthorUserID: registeredUserID,
		Title:        "Deleted topic",
		Slug:         "deleted-topic",
		DeletedAt:    ptrTime(topics["public"].CreatedAt),
	})
	if err != nil {
		t.Fatalf("CreateTopic deleted: %v", err)
	}
	deletedTopicPost, err := st.CreatePost(ctx, store.Post{
		TopicID:      deletedTopic.ID,
		ForumID:      forums["public"].ID,
		AuthorUserID: registeredUserID,
		PostNumber:   1,
		BodyMD:       "Post in deleted topic",
		BodyHTML:     "<p>Post in deleted topic</p>",
	})
	if err != nil {
		t.Fatalf("CreatePost in deleted topic: %v", err)
	}

	return &forumFixture{
		store:            st,
		service:          forum.NewService(st),
		authorizer:       forum.NewAuthorizer(st),
		viewers:          viewers,
		categories:       categories,
		forums:           forums,
		topics:           topics,
		posts:            posts,
		deletedPost:      deletedPost,
		deletedTopicPost: deletedTopicPost,
	}
}

func testForumAuthorization(t *testing.T, h *testdb.Harness) {
	t.Helper()
	fx := newForumFixture(t, h)
	ctx := context.Background()

	t.Run("permission_matrix", func(t *testing.T) {
		all := []forum.Permission{
			forum.PermissionView,
			forum.PermissionPostTopic,
			forum.PermissionReply,
			forum.PermissionAttach,
			forum.PermissionModerate,
		}
		viewOnly := []forum.Permission{forum.PermissionView}
		registeredPublic := []forum.Permission{
			forum.PermissionView,
			forum.PermissionPostTopic,
			forum.PermissionReply,
			forum.PermissionAttach,
		}
		registeredPrivate := []forum.Permission{forum.PermissionView, forum.PermissionReply}
		moderatorPrivate := []forum.Permission{
			forum.PermissionView,
			forum.PermissionReply,
			forum.PermissionModerate,
		}
		staff := []forum.Permission{
			forum.PermissionView,
			forum.PermissionReply,
			forum.PermissionModerate,
		}
		customPrivate := []forum.Permission{
			forum.PermissionView,
			forum.PermissionPostTopic,
			forum.PermissionReply,
			forum.PermissionAttach,
		}
		none := []forum.Permission{}

		cases := []struct {
			viewer string
			want   map[string][]forum.Permission
		}{
			{"guest", map[string][]forum.Permission{
				"public": viewOnly, "private": none, "staff": none, "hidden": none,
			}},
			{"registered", map[string][]forum.Permission{
				"public": registeredPublic, "private": registeredPrivate,
				"staff": none, "hidden": none,
			}},
			{"custom", map[string][]forum.Permission{
				"public": all, "private": customPrivate, "staff": staff, "hidden": none,
			}},
			{"moderator", map[string][]forum.Permission{
				"public": all, "private": moderatorPrivate, "staff": none, "hidden": none,
			}},
			{"plain", map[string][]forum.Permission{
				"public": none, "private": none, "staff": none, "hidden": none,
			}},
			{"admin", map[string][]forum.Permission{
				"public": all, "private": all, "staff": all, "hidden": all,
			}},
		}

		for _, tc := range cases {
			t.Run(tc.viewer, func(t *testing.T) {
				viewer := fx.viewers[tc.viewer]
				for forumKey, want := range tc.want {
					forumID := fx.forums[forumKey].ID
					perms, err := fx.authorizer.ForumPermissions(ctx, viewer, forumID)
					if err != nil {
						t.Fatalf("ForumPermissions(%s): %v", forumKey, err)
					}
					got := perms.List()
					if !slices.Equal(got, want) {
						t.Errorf("%s %s permissions = %v, want %v", tc.viewer, forumKey, got, want)
					}
					for _, permission := range all {
						wantAllowed := slices.Contains(want, permission)
						can, err := fx.authorizer.Can(ctx, viewer, forumID, permission)
						if err != nil {
							t.Fatalf("Can(%s, %s): %v", forumKey, permission, err)
						}
						if can != wantAllowed {
							t.Errorf("%s %s Can(%s) = %t, want %t", tc.viewer, forumKey, permission, can, wantAllowed)
						}
						err = fx.authorizer.Require(ctx, viewer, forumID, permission)
						switch {
						case wantAllowed && err != nil:
							t.Errorf("%s %s Require(%s) = %v, want nil", tc.viewer, forumKey, permission, err)
						case !wantAllowed && !errors.Is(err, forum.ErrForbidden):
							t.Errorf("%s %s Require(%s) = %v, want ErrForbidden", tc.viewer, forumKey, permission, err)
						}
					}
				}
			})
		}
	})

	t.Run("viewable_forums", func(t *testing.T) {
		cases := []struct {
			viewer string
			all    bool
			want   []string
		}{
			{"guest", false, []string{"public"}},
			{"registered", false, []string{"public", "private"}},
			{"custom", false, []string{"public", "private", "staff"}},
			{"moderator", false, []string{"public", "private"}},
			{"plain", false, nil},
			{"admin", true, nil},
		}
		for _, tc := range cases {
			t.Run(tc.viewer, func(t *testing.T) {
				visibility, err := fx.authorizer.ViewableForums(ctx, fx.viewers[tc.viewer])
				if err != nil {
					t.Fatalf("ViewableForums: %v", err)
				}
				if visibility.All != tc.all {
					t.Fatalf("All = %t, want %t", visibility.All, tc.all)
				}
				if tc.all {
					for _, f := range fx.forums {
						if !visibility.Contains(f.ID) {
							t.Errorf("admin visibility missing forum %d", f.ID)
						}
					}
					return
				}
				var got []string
				for key, f := range fx.forums {
					if visibility.Contains(f.ID) {
						got = append(got, key)
					}
				}
				slices.Sort(got)
				want := slices.Clone(tc.want)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Fatalf("viewable forums = %v, want %v", got, want)
				}
			})
		}
	})

	t.Run("category_and_forum_read_filtering", func(t *testing.T) {
		visibleCategories := map[string][]string{
			"guest":      {"general"},
			"registered": {"general"},
			"custom":     {"general"},
			"moderator":  {"general"},
			"plain":      {"general"},
			"admin":      {"general", "hidden"},
		}
		for viewerName, want := range visibleCategories {
			viewer := fx.viewers[viewerName]
			categories, err := fx.service.ListCategories(ctx, viewer)
			if err != nil {
				t.Fatalf("%s ListCategories: %v", viewerName, err)
			}
			got := make([]string, 0, len(categories))
			for _, category := range categories {
				got = append(got, category.Slug)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s ListCategories = %v, want %v", viewerName, got, want)
			}
		}

		if _, err := fx.service.GetCategory(ctx, fx.viewers["guest"], fx.categories["hidden"].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetCategory(hidden) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetCategoryBySlug(ctx, fx.viewers["guest"], "hidden"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetCategoryBySlug(hidden) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetCategory(ctx, fx.viewers["admin"], fx.categories["hidden"].ID); err != nil {
			t.Fatalf("admin GetCategory(hidden): %v", err)
		}

		forumExpectations := map[string]map[string]bool{
			"guest":      {"public": true, "private": false, "staff": false, "hidden": false},
			"registered": {"public": true, "private": true, "staff": false, "hidden": false},
			"custom":     {"public": true, "private": true, "staff": true, "hidden": false},
			"moderator":  {"public": true, "private": true, "staff": false, "hidden": false},
			"plain":      {"public": false, "private": false, "staff": false, "hidden": false},
			"admin":      {"public": true, "private": true, "staff": true, "hidden": true},
		}
		order := []string{"public", "private", "staff", "hidden"}
		for viewerName, wants := range forumExpectations {
			viewer := fx.viewers[viewerName]
			forums, err := fx.service.ListForums(ctx, viewer)
			if err != nil {
				t.Fatalf("%s ListForums: %v", viewerName, err)
			}
			var got []string
			for _, f := range forums {
				got = append(got, f.Slug)
			}
			var want []string
			for _, key := range order {
				if wants[key] {
					want = append(want, key)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s ListForums = %v, want %v", viewerName, got, want)
			}
			for key, shouldSee := range wants {
				f := fx.forums[key]
				_, err := fx.service.GetForum(ctx, viewer, f.ID)
				if shouldSee && err != nil {
					t.Errorf("%s GetForum(%s) = %v, want visible", viewerName, key, err)
				}
				if !shouldSee && !errors.Is(err, store.ErrNotFound) {
					t.Errorf("%s GetForum(%s) = %v, want ErrNotFound", viewerName, key, err)
				}
				_, err = fx.service.GetForumByCategoryAndSlug(ctx, viewer, f.CategoryID, f.Slug)
				if shouldSee && err != nil {
					t.Errorf("%s GetForumByCategoryAndSlug(%s) = %v, want visible", viewerName, key, err)
				}
				if !shouldSee && !errors.Is(err, store.ErrNotFound) {
					t.Errorf("%s GetForumByCategoryAndSlug(%s) = %v, want ErrNotFound", viewerName, key, err)
				}
			}
		}

		// A hidden category hides its forums from non-admins even when the
		// Guests group has view permission on that forum.
		guestForums, err := fx.service.ListForumsByCategory(ctx, fx.viewers["guest"], fx.categories["general"].ID)
		if err != nil {
			t.Fatalf("guest ListForumsByCategory(general): %v", err)
		}
		if len(guestForums) != 1 || guestForums[0].Slug != "public" {
			t.Fatalf("guest ListForumsByCategory(general) = %+v", guestForums)
		}
		if _, err := fx.service.ListForumsByCategory(ctx, fx.viewers["guest"], fx.categories["hidden"].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest ListForumsByCategory(hidden) = %v, want ErrNotFound", err)
		}
		adminHiddenForums, err := fx.service.ListForumsByCategory(ctx, fx.viewers["admin"], fx.categories["hidden"].ID)
		if err != nil {
			t.Fatalf("admin ListForumsByCategory(hidden): %v", err)
		}
		if len(adminHiddenForums) != 1 || adminHiddenForums[0].Slug != "hidden" {
			t.Fatalf("admin ListForumsByCategory(hidden) = %+v", adminHiddenForums)
		}
		if _, err := fx.service.GetForum(ctx, fx.viewers["guest"], 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetForum(missing) = %v, want ErrNotFound", err)
		}
	})

	t.Run("topic_and_post_read_filtering", func(t *testing.T) {
		topicVisibility := []struct {
			viewer  string
			forum   string
			visible bool
		}{
			{"guest", "public", true},
			{"guest", "private", false},
			{"guest", "hidden", false},
			{"registered", "private", true},
			{"custom", "staff", true},
			{"moderator", "private", true},
			{"plain", "public", false},
			{"admin", "hidden", true},
		}
		for _, tc := range topicVisibility {
			viewer := fx.viewers[tc.viewer]
			f := fx.forums[tc.forum]
			topic := fx.topics[tc.forum]
			post := fx.posts[tc.forum]

			topics, err := fx.service.ListTopics(ctx, viewer, f.ID, 10, 0)
			if tc.visible && err != nil {
				t.Errorf("%s ListTopics(%s) = %v, want visible", tc.viewer, tc.forum, err)
			}
			if tc.visible && len(topics) == 0 {
				t.Errorf("%s ListTopics(%s) returned no topics", tc.viewer, tc.forum)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s ListTopics(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}
			count, err := fx.service.CountTopics(ctx, viewer, f.ID)
			if tc.visible && (err != nil || count == 0) {
				t.Errorf("%s CountTopics(%s) = %d, %v, want >0", tc.viewer, tc.forum, count, err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s CountTopics(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}

			gotTopic, err := fx.service.GetTopic(ctx, viewer, topic.ID)
			if tc.visible && (err != nil || gotTopic.ID != topic.ID) {
				t.Errorf("%s GetTopic(%s) = %+v, %v", tc.viewer, tc.forum, gotTopic, err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s GetTopic(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}
			bySlug, err := fx.service.GetTopicBySlug(ctx, viewer, f.ID, topic.Slug)
			if tc.visible && (err != nil || bySlug.ID != topic.ID) {
				t.Errorf("%s GetTopicBySlug(%s) = %+v, %v", tc.viewer, tc.forum, bySlug, err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s GetTopicBySlug(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}

			posts, err := fx.service.ListPosts(ctx, viewer, topic.ID, 10, 0)
			if tc.visible && (err != nil || len(posts) == 0) {
				t.Errorf("%s ListPosts(%s) = %d posts, %v, want >0", tc.viewer, tc.forum, len(posts), err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s ListPosts(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}
			postCount, err := fx.service.CountPosts(ctx, viewer, topic.ID)
			if tc.visible && (err != nil || postCount == 0) {
				t.Errorf("%s CountPosts(%s) = %d, %v, want >0", tc.viewer, tc.forum, postCount, err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s CountPosts(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}
			gotPost, err := fx.service.GetPost(ctx, viewer, post.ID)
			if tc.visible && (err != nil || gotPost.ID != post.ID) {
				t.Errorf("%s GetPost(%s) = %+v, %v", tc.viewer, tc.forum, gotPost, err)
			}
			if !tc.visible && !errors.Is(err, store.ErrNotFound) {
				t.Errorf("%s GetPost(%s) = %v, want ErrNotFound", tc.viewer, tc.forum, err)
			}
		}

		// Deleted posts and deleted topics are hidden from regular viewers but
		// remain visible to moderators and administrators.
		if _, err := fx.service.GetPost(ctx, fx.viewers["registered"], fx.deletedPost.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("registered GetPost(deleted) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["moderator"], fx.deletedPost.ID); err != nil {
			t.Fatalf("moderator GetPost(deleted): %v", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["admin"], fx.deletedPost.ID); err != nil {
			t.Fatalf("admin GetPost(deleted): %v", err)
		}

		deletedTopic, err := fx.store.GetTopicBySlug(ctx, fx.forums["public"].ID, "deleted-topic")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.service.GetTopic(ctx, fx.viewers["registered"], deletedTopic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("registered GetTopic(deleted) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetTopic(ctx, fx.viewers["moderator"], deletedTopic.ID); err != nil {
			t.Fatalf("moderator GetTopic(deleted): %v", err)
		}
		if _, err := fx.service.GetTopic(ctx, fx.viewers["admin"], deletedTopic.ID); err != nil {
			t.Fatalf("admin GetTopic(deleted): %v", err)
		}
		if _, err := fx.service.GetTopic(ctx, fx.viewers["guest"], 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetTopic(missing) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["guest"], 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetPost(missing) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["registered"], fx.deletedTopicPost.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("registered GetPost(deleted topic) = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["moderator"], fx.deletedTopicPost.ID); err != nil {
			t.Fatalf("moderator GetPost(deleted topic): %v", err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["admin"], fx.deletedTopicPost.ID); err != nil {
			t.Fatalf("admin GetPost(deleted topic): %v", err)
		}

		// A post whose denormalized forum disagrees with its topic must fail
		// closed instead of trusting the public forum ID.
		mismatchedTopic, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID:      fx.forums["private"].ID,
			AuthorUserID: string(fx.viewers["registered"].User.ID),
			Title:        "Mismatched",
			Slug:         "mismatched-topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		mismatchedPost, err := fx.store.CreatePost(ctx, store.Post{
			TopicID:      mismatchedTopic.ID,
			ForumID:      fx.forums["public"].ID,
			AuthorUserID: string(fx.viewers["registered"].User.ID),
			PostNumber:   1,
			BodyMD:       "Mismatched",
			BodyHTML:     "<p>Mismatched</p>",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.service.GetPost(ctx, fx.viewers["guest"], mismatchedPost.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest GetPost(mismatched forum) = %v, want ErrNotFound", err)
		}
	})

	t.Run("topic_view_and_permalinks", func(t *testing.T) {
		userID := string(fx.viewers["registered"].User.ID)
		pagedTopic, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID:      fx.forums["public"].ID,
			AuthorUserID: userID,
			Title:        "Paged topic",
			Slug:         "paged-topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		var pagedPosts []store.Post
		for i := int64(1); i <= 3; i++ {
			post, err := fx.store.CreatePost(ctx, store.Post{
				TopicID:      pagedTopic.ID,
				ForumID:      fx.forums["public"].ID,
				AuthorUserID: userID,
				PostNumber:   i,
				BodyMD:       "Paged body",
				BodyHTML:     "<p>Paged body</p>",
			})
			if err != nil {
				t.Fatalf("CreatePost paged %d: %v", i, err)
			}
			pagedPosts = append(pagedPosts, post)
		}

		page1, err := fx.service.GetTopicPage(ctx, fx.viewers["guest"], pagedTopic.ID, 1, 2)
		if err != nil {
			t.Fatalf("guest GetTopicPage page 1: %v", err)
		}
		if page1.Topic.ID != pagedTopic.ID || page1.Forum.ID != fx.forums["public"].ID ||
			page1.Category.ID != fx.categories["general"].ID ||
			page1.TotalPosts != 3 || page1.TotalPages != 2 || page1.Page != 1 || page1.PerPage != 2 {
			t.Fatalf("guest GetTopicPage page 1 = %+v", page1)
		}
		if len(page1.Posts) != 2 || page1.Posts[0].Post.ID != pagedPosts[0].ID || page1.Posts[1].Post.ID != pagedPosts[1].ID {
			t.Fatalf("guest GetTopicPage page 1 posts = %+v", page1.Posts)
		}
		for _, listing := range page1.Posts {
			if listing.Author == nil || listing.Author.User.ID != userID ||
				listing.Author.User.Username == "" || listing.Author.JoinedAt.IsZero() {
				t.Fatalf("post author card = %+v", listing.Author)
			}
		}
		page2, err := fx.service.GetTopicPage(ctx, fx.viewers["guest"], pagedTopic.ID, 2, 2)
		if err != nil {
			t.Fatalf("guest GetTopicPage page 2: %v", err)
		}
		if len(page2.Posts) != 1 || page2.Posts[0].Post.ID != pagedPosts[2].ID {
			t.Fatalf("guest GetTopicPage page 2 posts = %+v", page2.Posts)
		}
		if _, err := fx.service.GetTopicPage(ctx, fx.viewers["guest"], pagedTopic.ID, 3, 2); !errors.Is(err, forum.ErrPageOutOfRange) {
			t.Fatalf("out-of-range GetTopicPage error = %v, want ErrPageOutOfRange", err)
		}
		if _, err := fx.service.GetTopicPage(ctx, fx.viewers["guest"], pagedTopic.ID, 1, 0); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("invalid per-page GetTopicPage error = %v, want ErrInvalidPagination", err)
		}
		if _, err := fx.service.GetTopicPage(ctx, fx.viewers["guest"], fx.topics["private"].ID, 1, 2); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest hidden GetTopicPage error = %v, want ErrNotFound", err)
		}

		permalink, err := fx.service.GetPostPermalink(ctx, fx.viewers["guest"], pagedPosts[2].ID, 2)
		if err != nil {
			t.Fatalf("guest GetPostPermalink: %v", err)
		}
		if permalink.Post.ID != pagedPosts[2].ID || permalink.Topic.ID != pagedTopic.ID || permalink.Page != 2 {
			t.Fatalf("guest GetPostPermalink = %+v", permalink)
		}
		firstPermalink, err := fx.service.GetPostPermalink(ctx, fx.viewers["guest"], pagedPosts[0].ID, 2)
		if err != nil || firstPermalink.Page != 1 {
			t.Fatalf("guest GetPostPermalink first = %+v, %v", firstPermalink, err)
		}
		if _, err := fx.service.GetPostPermalink(ctx, fx.viewers["guest"], fx.deletedPost.ID, 2); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest deleted GetPostPermalink error = %v, want ErrNotFound", err)
		}
		if _, err := fx.service.GetPostPermalink(ctx, fx.viewers["moderator"], fx.deletedPost.ID, 2); err != nil {
			t.Fatalf("moderator deleted GetPostPermalink: %v", err)
		}
		if _, err := fx.service.GetPostPermalink(ctx, fx.viewers["guest"], fx.posts["private"].ID, 2); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest hidden GetPostPermalink error = %v, want ErrNotFound", err)
		}
	})
}

func ptrTime(v time.Time) *time.Time {
	return &v
}
