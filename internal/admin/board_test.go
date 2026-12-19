package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

type boardAdminFixture struct {
	h       *testdb.Harness
	st      store.Store
	svc     *admin.BoardService
	admin   *auth.Viewer
	member  *auth.Viewer
	adminID string
}

func newBoardAdminFixture(t *testing.T, h *testdb.Harness) *boardAdminFixture {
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
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote admin: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{
		ID: core.ID(h.UserID), Username: "admin", Role: core.RoleAdmin, IsVerified: true,
	}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{
		ID: core.ID(h.UserID), Username: "member", Role: core.RoleUser, IsVerified: true,
	}}
	return &boardAdminFixture{
		h:       h,
		st:      st,
		svc:     admin.NewBoardService(st),
		admin:   adminViewer,
		member:  memberViewer,
		adminID: h.UserID,
	}
}

type boardAuditRow struct {
	ActorUserID string
	TargetType  string
	TargetID    string
	ForumID     int64
	Metadata    string
}

func loadBoardAuditRows(t *testing.T, h *testdb.Harness, action string) []boardAuditRow {
	t.Helper()
	ctx := context.Background()
	var rows []boardAuditRow
	switch h.Config.DatabaseDriver {
	case "sqlite":
		result, err := h.DB.SQLite.QueryContext(ctx,
			`SELECT actor_user_id, target_type, COALESCE(target_id, ''), COALESCE(forum_id, 0), metadata
			 FROM audit_log WHERE action = ? ORDER BY id`, action)
		if err != nil {
			t.Fatal(err)
		}
		defer result.Close()
		for result.Next() {
			var row boardAuditRow
			if err := result.Scan(&row.ActorUserID, &row.TargetType, &row.TargetID, &row.ForumID, &row.Metadata); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, row)
		}
		if err := result.Err(); err != nil {
			t.Fatal(err)
		}
	case "postgres":
		result, err := h.DB.Postgres.Query(ctx,
			`SELECT actor_user_id::text, target_type, COALESCE(target_id, ''), COALESCE(forum_id, 0), metadata::text
			 FROM audit_log WHERE action = $1 ORDER BY id`, action)
		if err != nil {
			t.Fatal(err)
		}
		defer result.Close()
		for result.Next() {
			var row boardAuditRow
			if err := result.Scan(&row.ActorUserID, &row.TargetType, &row.TargetID, &row.ForumID, &row.Metadata); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, row)
		}
		if err := result.Err(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}
	return rows
}

func boardValidationField(err error) string {
	var validation *admin.ValidationError
	if errors.As(err, &validation) {
		return validation.Field
	}
	return ""
}

func boardAuditMetadata(t *testing.T, raw string) map[string]any {
	t.Helper()
	var metadata map[string]any
	if err := json.Unmarshal([]byte(raw), &metadata); err != nil {
		t.Fatalf("decode audit metadata %q: %v", raw, err)
	}
	return metadata
}

func TestBoardCategoryAdminSQLite(t *testing.T) {
	testBoardCategoryAdmin(t, testdb.NewSQLite(t))
}

func TestBoardCategoryAdminPostgres(t *testing.T) {
	testBoardCategoryAdmin(t, testdb.NewPostgres(t))
}

func testBoardCategoryAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newBoardAdminFixture(t, h)

	if _, err := fx.svc.ListCategories(ctx, fx.member); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListCategories error = %v, want ErrForbidden", err)
	}
	if _, err := fx.svc.CreateCategory(ctx, fx.member, admin.CategoryInput{Title: "No", IsVisible: true}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member CreateCategory error = %v, want ErrForbidden", err)
	}

	catFirst, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: " General ", Description: " General talk ", IsVisible: true,
	})
	if err != nil {
		t.Fatalf("CreateCategory first: %v", err)
	}
	if catFirst.ID == 0 || catFirst.Title != "General" || catFirst.Slug != "general" ||
		catFirst.Description != "General talk" || catFirst.Position != 0 || !catFirst.IsVisible {
		t.Fatalf("first category = %+v", catFirst)
	}
	catSecond, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "News", Slug: "news", IsVisible: false,
	})
	if err != nil {
		t.Fatalf("CreateCategory second: %v", err)
	}
	if catSecond.Position != 1 || catSecond.IsVisible || catSecond.Slug != "news" {
		t.Fatalf("second category = %+v", catSecond)
	}
	catThird, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "Off Topic", IsVisible: true,
	})
	if err != nil {
		t.Fatalf("CreateCategory third: %v", err)
	}
	if catThird.Slug != "off-topic" || catThird.Position != 2 {
		t.Fatalf("third category = %+v", catThird)
	}
	if _, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "Duplicate", Slug: "news", IsVisible: true,
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("duplicate explicit slug error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "   ", IsVisible: true}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "title" {
		t.Fatalf("empty title error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "Bad Slug", Slug: "Bad Slug", IsVisible: true,
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("invalid slug error = %v (field %q)", err, boardValidationField(err))
	}

	updatedFirst, err := fx.svc.UpdateCategory(ctx, fx.admin, catFirst.ID, admin.CategoryInput{
		Title: "General Updated", Slug: "general-updated", Description: " Updated description ", IsVisible: false,
	})
	if err != nil {
		t.Fatalf("UpdateCategory: %v", err)
	}
	if updatedFirst.Title != "General Updated" || updatedFirst.Slug != "general-updated" ||
		updatedFirst.Description != "Updated description" || updatedFirst.IsVisible ||
		updatedFirst.Position != catFirst.Position {
		t.Fatalf("updated category = %+v", updatedFirst)
	}
	if _, err := fx.svc.UpdateCategory(ctx, fx.admin, catFirst.ID, admin.CategoryInput{
		Title: "Conflict", Slug: "news", IsVisible: true,
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("update duplicate slug error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.UpdateCategory(ctx, fx.admin, 999999, admin.CategoryInput{
		Title: "Missing", Slug: "missing", IsVisible: true,
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update missing category error = %v, want ErrNotFound", err)
	}

	if err := fx.svc.MoveCategory(ctx, fx.admin, catThird.ID, "up"); err != nil {
		t.Fatalf("MoveCategory third up: %v", err)
	}
	categories, err := fx.svc.ListCategories(ctx, fx.admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 3 || categories[0].ID != catFirst.ID ||
		categories[1].ID != catThird.ID || categories[2].ID != catSecond.ID ||
		categories[0].Position != 0 || categories[1].Position != 1 || categories[2].Position != 2 {
		t.Fatalf("categories after move up = %+v", categories)
	}
	if err := fx.svc.MoveCategory(ctx, fx.admin, catFirst.ID, "up"); err != nil {
		t.Fatalf("no-op MoveCategory up: %v", err)
	}
	if err := fx.svc.MoveCategory(ctx, fx.admin, catFirst.ID, "down"); err != nil {
		t.Fatalf("MoveCategory first down: %v", err)
	}
	categories, err = fx.svc.ListCategories(ctx, fx.admin)
	if err != nil {
		t.Fatal(err)
	}
	if categories[0].ID != catThird.ID || categories[1].ID != catFirst.ID || categories[2].ID != catSecond.ID {
		t.Fatalf("categories after move down = %+v", categories)
	}
	if err := fx.svc.MoveCategory(ctx, fx.admin, catFirst.ID, "sideways"); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "direction" {
		t.Fatalf("invalid move direction error = %v (field %q)", err, boardValidationField(err))
	}
	if err := fx.svc.MoveCategory(ctx, fx.admin, 999999, "up"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("move missing category error = %v, want ErrNotFound", err)
	}

	blocking, err := fx.st.CreateForum(ctx, store.Forum{
		CategoryID: catFirst.ID, Title: "Blocking forum", Slug: "blocking-forum",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.DeleteCategory(ctx, fx.admin, catFirst.ID); !errors.Is(err, admin.ErrCategoryNotEmpty) {
		t.Fatalf("delete non-empty category error = %v, want ErrCategoryNotEmpty", err)
	}
	if _, err := fx.svc.GetCategory(ctx, fx.admin, catFirst.ID); err != nil {
		t.Fatalf("non-empty category was deleted: %v", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, blocking.ID); err != nil {
		t.Fatalf("delete blocking forum: %v", err)
	}
	if err := fx.svc.DeleteCategory(ctx, fx.admin, catFirst.ID); err != nil {
		t.Fatalf("delete empty category: %v", err)
	}
	if err := fx.svc.DeleteCategory(ctx, fx.admin, catFirst.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing category error = %v, want ErrNotFound", err)
	}
	if _, err := fx.svc.ListForums(ctx, fx.member); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListForums error = %v, want ErrForbidden", err)
	}

	creates := loadBoardAuditRows(t, h, admin.ActionCategoryCreate)
	if len(creates) != 3 {
		t.Fatalf("category create audit rows = %+v, want 3", creates)
	}
	for _, row := range creates {
		if row.ActorUserID != fx.adminID || row.TargetType != "category" || row.TargetID == "" {
			t.Fatalf("category create audit row = %+v", row)
		}
	}
	updates := loadBoardAuditRows(t, h, admin.ActionCategoryUpdate)
	if len(updates) != 1 || updates[0].TargetID != strconv.FormatInt(catFirst.ID, 10) {
		t.Fatalf("category update audit rows = %+v", updates)
	}
	if metadata := boardAuditMetadata(t, updates[0].Metadata); metadata["is_visible"] != false || metadata["slug"] != "general-updated" {
		t.Fatalf("category update metadata = %#v", metadata)
	}
	reorders := loadBoardAuditRows(t, h, admin.ActionCategoryReorder)
	if len(reorders) != 2 {
		t.Fatalf("category reorder audit rows = %+v, want 2", reorders)
	}
	if metadata := boardAuditMetadata(t, reorders[0].Metadata); metadata["direction"] != "up" || metadata["position"] != float64(1) {
		t.Fatalf("category reorder metadata = %#v", metadata)
	}
	deletes := loadBoardAuditRows(t, h, admin.ActionCategoryDelete)
	if len(deletes) != 1 || deletes[0].TargetID != strconv.FormatInt(catFirst.ID, 10) {
		t.Fatalf("category delete audit rows = %+v", deletes)
	}
	if metadata := boardAuditMetadata(t, deletes[0].Metadata); metadata["slug"] != "general-updated" {
		t.Fatalf("category delete metadata = %#v", metadata)
	}
}

func TestBoardForumAdminSQLite(t *testing.T) {
	testBoardForumAdmin(t, testdb.NewSQLite(t))
}

func TestBoardForumAdminPostgres(t *testing.T) {
	testBoardForumAdmin(t, testdb.NewPostgres(t))
}

func testBoardForumAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newBoardAdminFixture(t, h)

	catFirst, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "First", IsVisible: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	catSecond, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{
		Title: "Second", IsVisible: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	general, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "General Discussion", Description: " Chat ",
	})
	if err != nil {
		t.Fatalf("CreateForum general: %v", err)
	}
	if general.ID == 0 || general.Slug != "general-discussion" || general.ParentForumID != nil ||
		general.Position != 0 || general.IsArchived || general.CategoryID != catFirst.ID {
		t.Fatalf("general forum = %+v", general)
	}
	guests, err := fx.st.GetGroupBySlug(ctx, "guests")
	if err != nil {
		t.Fatal(err)
	}
	registered, err := fx.st.GetGroupBySlug(ctx, "registered")
	if err != nil {
		t.Fatal(err)
	}
	permissions, err := fx.st.ListForumPermissions(ctx, general.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(permissions) != 5 {
		t.Fatalf("seeded forum permissions = %+v, want 5", permissions)
	}
	hasPermission := func(groupID int64, permission string) bool {
		for _, row := range permissions {
			if row.GroupID == groupID && row.Permission == permission {
				return true
			}
		}
		return false
	}
	if !hasPermission(guests.ID, "view") || hasPermission(guests.ID, "reply") ||
		!hasPermission(registered.ID, "view") || !hasPermission(registered.ID, "post_topic") ||
		!hasPermission(registered.ID, "reply") || !hasPermission(registered.ID, "attach") {
		t.Fatalf("seeded forum permissions mismatch: %+v", permissions)
	}

	private, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "Staff Room", Slug: "staff", IsPrivate: true,
	})
	if err != nil {
		t.Fatalf("CreateForum private: %v", err)
	}
	if private.Position != 1 {
		t.Fatalf("private forum position = %d, want 1", private.Position)
	}
	privatePermissions, err := fx.st.ListForumPermissions(ctx, private.ID)
	if err != nil || len(privatePermissions) != 0 {
		t.Fatalf("private forum permissions = %+v, %v, want none", privatePermissions, err)
	}
	second, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "Second", Slug: "second",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Position != 2 {
		t.Fatalf("second forum position = %d, want 2", second.Position)
	}
	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "Dup", Slug: "second",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("duplicate forum slug error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: 999999, Title: "Missing category",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "category_id" {
		t.Fatalf("missing category error = %v (field %q)", err, boardValidationField(err))
	}

	sub, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &general.ID, Title: "Subforum", IsPrivate: true,
	})
	if err != nil {
		t.Fatalf("CreateForum subforum: %v", err)
	}
	if sub.ParentForumID == nil || *sub.ParentForumID != general.ID || sub.Position != 0 {
		t.Fatalf("subforum = %+v", sub)
	}
	subTwo, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &general.ID, Title: "Subforum Two",
	})
	if err != nil {
		t.Fatalf("CreateForum second subforum: %v", err)
	}
	if subTwo.Position != 1 || subTwo.ParentForumID == nil || *subTwo.ParentForumID != general.ID {
		t.Fatalf("second subforum = %+v", subTwo)
	}
	subTwoPermissions, err := fx.st.ListForumPermissions(ctx, subTwo.ID)
	if err != nil || len(subTwoPermissions) != 5 {
		t.Fatalf("public subforum permissions = %+v, %v, want 5", subTwoPermissions, err)
	}

	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &sub.ID, Title: "Too Deep",
	}); !errors.Is(err, admin.ErrForumDepth) {
		t.Fatalf("grandchild create error = %v, want ErrForumDepth", err)
	}
	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: int64Ptr(999999), Title: "Missing parent",
	}); !errors.Is(err, admin.ErrForumParentInvalid) {
		t.Fatalf("missing parent create error = %v, want ErrForumParentInvalid", err)
	}
	otherCategoryForum, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catSecond.ID, Title: "Other", Slug: "other",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &otherCategoryForum.ID, Title: "Cross category",
	}); !errors.Is(err, admin.ErrForumParentInvalid) {
		t.Fatalf("cross-category parent create error = %v, want ErrForumParentInvalid", err)
	}

	if _, err := fx.svc.UpdateForum(ctx, fx.admin, general.ID, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &sub.ID, Title: general.Title, Slug: general.Slug,
	}); !errors.Is(err, admin.ErrForumCycle) {
		t.Fatalf("parent=child update error = %v, want ErrForumCycle", err)
	}
	if _, err := fx.svc.UpdateForum(ctx, fx.admin, general.ID, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &general.ID, Title: general.Title, Slug: general.Slug,
	}); !errors.Is(err, admin.ErrForumCycle) {
		t.Fatalf("self-parent update error = %v, want ErrForumCycle", err)
	}
	if _, err := fx.svc.UpdateForum(ctx, fx.admin, general.ID, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &private.ID, Title: general.Title, Slug: general.Slug,
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "parent_forum_id" {
		t.Fatalf("parent with children update error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.UpdateForum(ctx, fx.admin, general.ID, admin.ForumInput{
		CategoryID: catSecond.ID, Title: general.Title, Slug: general.Slug,
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "category_id" {
		t.Fatalf("category move with children error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.UpdateForum(ctx, fx.admin, sub.ID, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &subTwo.ID, Title: sub.Title, Slug: sub.Slug,
	}); !errors.Is(err, admin.ErrForumDepth) {
		t.Fatalf("subforum under subforum update error = %v, want ErrForumDepth", err)
	}
	if _, err := fx.svc.UpdateForum(ctx, fx.admin, private.ID, admin.ForumInput{
		CategoryID: catFirst.ID, Title: private.Title, Slug: "second",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("duplicate update slug error = %v (field %q)", err, boardValidationField(err))
	}

	archivedSub, err := fx.svc.UpdateForum(ctx, fx.admin, sub.ID, admin.ForumInput{
		CategoryID: catFirst.ID, ParentForumID: &general.ID, Title: "Subforum Renamed",
		Slug: "subforum-renamed", Description: " Updated ", IsArchived: true,
	})
	if err != nil {
		t.Fatalf("UpdateForum archive: %v", err)
	}
	if archivedSub.Title != "Subforum Renamed" || archivedSub.Slug != "subforum-renamed" ||
		archivedSub.Description != "Updated" || !archivedSub.IsArchived || archivedSub.ParentForumID == nil ||
		*archivedSub.ParentForumID != general.ID {
		t.Fatalf("archived subforum = %+v", archivedSub)
	}

	if err := fx.svc.MoveForum(ctx, fx.admin, second.ID, "up"); err != nil {
		t.Fatalf("MoveForum second up: %v", err)
	}
	forums, err := fx.svc.ListForums(ctx, fx.admin)
	if err != nil {
		t.Fatal(err)
	}
	var firstCategoryForums []store.Forum
	for _, board := range forums {
		if board.CategoryID == catFirst.ID && board.ParentForumID == nil {
			firstCategoryForums = append(firstCategoryForums, board)
		}
	}
	if len(firstCategoryForums) != 3 || firstCategoryForums[0].ID != general.ID ||
		firstCategoryForums[1].ID != second.ID || firstCategoryForums[2].ID != private.ID ||
		firstCategoryForums[1].Position != 1 || firstCategoryForums[2].Position != 2 {
		t.Fatalf("top-level forums after move up = %+v", firstCategoryForums)
	}
	if err := fx.svc.MoveForum(ctx, fx.admin, general.ID, "up"); err != nil {
		t.Fatalf("no-op MoveForum up: %v", err)
	}
	if err := fx.svc.MoveForum(ctx, fx.admin, general.ID, "down"); err != nil {
		t.Fatalf("MoveForum general down: %v", err)
	}
	forums, err = fx.svc.ListForums(ctx, fx.admin)
	if err != nil {
		t.Fatal(err)
	}
	firstCategoryForums = firstCategoryForums[:0]
	for _, board := range forums {
		if board.CategoryID == catFirst.ID && board.ParentForumID == nil {
			firstCategoryForums = append(firstCategoryForums, board)
		}
	}
	if firstCategoryForums[0].ID != second.ID || firstCategoryForums[1].ID != general.ID || firstCategoryForums[2].ID != private.ID {
		t.Fatalf("top-level forums after move down = %+v", firstCategoryForums)
	}
	if err := fx.svc.MoveForum(ctx, fx.admin, subTwo.ID, "up"); err != nil {
		t.Fatalf("MoveForum subforum up: %v", err)
	}
	subForums, err := fx.st.ListForumsByCategory(ctx, catFirst.ID)
	if err != nil {
		t.Fatal(err)
	}
	var subSiblings []store.Forum
	for _, board := range subForums {
		if sameParentID(board.ParentForumID, &general.ID) {
			subSiblings = append(subSiblings, board)
		}
	}
	if len(subSiblings) != 2 || subSiblings[0].ID != subTwo.ID || subSiblings[1].ID != sub.ID ||
		subSiblings[0].Position != 0 || subSiblings[1].Position != 1 {
		t.Fatalf("subforum siblings after move = %+v", subSiblings)
	}

	// Archive behavior: update toggles archive state.
	secondArchived, err := fx.svc.UpdateForum(ctx, fx.admin, second.ID, admin.ForumInput{
		CategoryID: catFirst.ID, Title: second.Title, Slug: second.Slug, IsArchived: true,
	})
	if err != nil || !secondArchived.IsArchived {
		t.Fatalf("archive second forum = %+v, %v", secondArchived, err)
	}

	if err := fx.svc.DeleteForum(ctx, fx.admin, general.ID); !errors.Is(err, admin.ErrForumNotEmpty) {
		t.Fatalf("delete forum with subforums error = %v, want ErrForumNotEmpty", err)
	}
	if _, err := fx.st.CreateTopic(ctx, store.Topic{
		ForumID: second.ID, AuthorUserID: h.UserID, Title: "Stored topic", Slug: "stored-topic",
	}); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, second.ID); !errors.Is(err, admin.ErrForumNotEmpty) {
		t.Fatalf("delete forum with topic error = %v, want ErrForumNotEmpty", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, private.ID); err != nil {
		t.Fatalf("delete empty private forum: %v", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, private.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing forum error = %v, want ErrNotFound", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, sub.ID); err != nil {
		t.Fatalf("delete empty subforum: %v", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, subTwo.ID); err != nil {
		t.Fatalf("delete empty second subforum: %v", err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, general.ID); err != nil {
		t.Fatalf("delete forum after removing subforums: %v", err)
	}

	creates := loadBoardAuditRows(t, h, admin.ActionForumCreate)
	if len(creates) != 6 {
		t.Fatalf("forum create audit rows = %d, want 6", len(creates))
	}
	for _, row := range creates {
		if row.ActorUserID != fx.adminID || row.TargetType != "forum" || row.TargetID == "" || row.ForumID == 0 {
			t.Fatalf("forum create audit row = %+v", row)
		}
	}
	if metadata := boardAuditMetadata(t, creates[0].Metadata); metadata["permissions_seeded"] != true || metadata["slug"] != "general-discussion" {
		t.Fatalf("general create metadata = %#v", metadata)
	}
	if metadata := boardAuditMetadata(t, creates[1].Metadata); metadata["is_private"] != true || metadata["permissions_seeded"] != false {
		t.Fatalf("private create metadata = %#v", metadata)
	}
	updates := loadBoardAuditRows(t, h, admin.ActionForumUpdate)
	if len(updates) != 2 {
		t.Fatalf("forum update audit rows = %d, want 2", len(updates))
	}
	for _, row := range updates {
		if metadata := boardAuditMetadata(t, row.Metadata); metadata["is_archived"] != true {
			t.Fatalf("forum update metadata = %#v, want archived", metadata)
		}
	}
	reorders := loadBoardAuditRows(t, h, admin.ActionForumReorder)
	if len(reorders) != 3 {
		t.Fatalf("forum reorder audit rows = %+v, want 3", reorders)
	}
	if metadata := boardAuditMetadata(t, reorders[0].Metadata); metadata["direction"] != "up" || metadata["position"] != float64(1) {
		t.Fatalf("forum reorder metadata = %#v", metadata)
	}
	deletes := loadBoardAuditRows(t, h, admin.ActionForumDelete)
	if len(deletes) != 4 {
		t.Fatalf("forum delete audit rows = %+v, want 4", deletes)
	}
	for _, row := range deletes {
		if row.ForumID == 0 {
			t.Fatalf("forum delete audit row = %+v", row)
		}
		if metadata := boardAuditMetadata(t, row.Metadata); metadata["deleted_topic_count"] != float64(0) {
			t.Fatalf("forum delete metadata = %#v", metadata)
		}
	}

	// Soft-deleted and merged topics are still retained and block forum deletion.
	storedTarget, err := fx.st.GetTopicBySlug(ctx, second.ID, "stored-topic")
	if err != nil {
		t.Fatal(err)
	}
	retained, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "Retained topics", Slug: "retained-topics", IsPrivate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	deletedTopic, err := fx.st.CreateTopic(ctx, store.Topic{
		ForumID: retained.ID, AuthorUserID: h.UserID, Title: "Deleted topic", Slug: "deleted-topic",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.SoftDeleteTopic(ctx, deletedTopic.ID, h.UserID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.st.CreateTopic(ctx, store.Topic{
		ForumID: retained.ID, AuthorUserID: h.UserID, Title: "Merged topic", Slug: "merged-topic",
		MergedIntoTopicID: &storedTarget.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.DeleteForum(ctx, fx.admin, retained.ID); !errors.Is(err, admin.ErrForumNotEmpty) {
		t.Fatalf("delete forum with retained topics error = %v, want ErrForumNotEmpty", err)
	}

	// A stale admin viewer cannot create a board resource: audit revalidation
	// rejects it and the transaction rolls back.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: catFirst.ID, Title: "Stale", Slug: "stale",
	}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin CreateForum error = %v, want ErrForbidden", err)
	}
	if _, err := fx.st.GetForumByCategoryAndSlug(ctx, catFirst.ID, "stale"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale admin created forum: %v", err)
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}

func sameParentID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func TestBoardCrossCategoryParentUpdatePostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newBoardAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	catFirst, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "Fish", Slug: "fish", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	catSecond, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "Birds", Slug: "birds", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: catFirst.ID, Title: "First", Slug: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fx.svc.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: catSecond.ID, Title: "Second", Slug: "second"})
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	update := func(id, categoryID int64, parentID *int64) {
		defer wg.Done()
		_, err := fx.svc.UpdateForum(ctx, fx.admin, id, admin.ForumInput{
			CategoryID: categoryID, ParentForumID: parentID, Title: "Invalid parent", Slug: "invalid-parent-" + strconv.FormatInt(id, 10),
		})
		errs <- err
	}
	wg.Add(2)
	go update(first.ID, catFirst.ID, &second.ID)
	go update(second.ID, catSecond.ID, &first.ID)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("cross-category parent updates deadlocked")
	}
	close(errs)
	for err := range errs {
		if !errors.Is(err, admin.ErrForumParentInvalid) {
			t.Fatalf("cross-category parent update error = %v, want ErrForumParentInvalid", err)
		}
	}
}

type categoryLockHookStore struct {
	store.Store
	hook      func() error
	triggered bool
}

func (s *categoryLockHookStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&categoryLockHookTxStore{Store: tx, parent: s})
	})
}

type categoryLockHookTxStore struct {
	store.Store
	parent *categoryLockHookStore
}

func (s *categoryLockHookTxStore) LockCategoryByID(ctx context.Context, id int64) (store.Category, error) {
	locked, err := s.Store.LockCategoryByID(ctx, id)
	if err != nil {
		return store.Category{}, err
	}
	if !s.parent.triggered && s.parent.hook != nil {
		s.parent.triggered = true
		if err := s.parent.hook(); err != nil {
			return store.Category{}, err
		}
	}
	return locked, nil
}

func TestMoveCategoryRetriesConcurrentCreatePostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newBoardAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "One", Slug: "one", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fx.svc.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "Two", Slug: "two", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	hooked := &categoryLockHookStore{Store: fx.st, hook: func() error {
		_, err := admin.NewBoardService(fx.st).CreateCategory(ctx, fx.admin, admin.CategoryInput{
			Title: "Concurrent", Slug: "concurrent", IsVisible: true,
		})
		return err
	}}
	svc := admin.NewBoardService(hooked)
	if err := svc.MoveCategory(ctx, fx.admin, second.ID, "up"); err != nil {
		t.Fatalf("MoveCategory with concurrent create: %v", err)
	}
	categories, err := fx.st.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 3 || categories[0].ID != second.ID || categories[1].ID != first.ID || categories[2].Slug != "concurrent" {
		t.Fatalf("categories after retried move = %+v", categories)
	}
}
