package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/store"
)

func loginHTTPAdmin(t *testing.T, fx *accountFixture) (*accountClient, string) {
	t.Helper()
	result := fx.registerUser(t, "http-admin@example.com", "httpadmin", "TestPassword123!", true)
	promoted, err := fx.harness.Auth.UpdateRole(context.Background(), result.User.ID, core.RoleAdmin)
	if err != nil {
		t.Fatalf("promote HTTP admin: %v", err)
	}
	client := loginAccountClient(t, fx, "http-admin@example.com", "TestPassword123!")
	return client, string(promoted.ID)
}

func TestAdminCategoryHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		admin, _ := loginHTTPAdmin(t, fx)
		ctx := context.Background()

		rec := admin.get("/admin/categories")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/categories status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("categories Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			"Categories",
			"New category",
			`id="create-category-form"`,
			`action="/admin/categories"`,
			`name="title"`,
			`name="slug"`,
			`name="description"`,
			`name="is_visible"`,
			`name="csrf_token"`,
			"No categories yet",
		)

		createValues := url.Values{
			"title":       {"General"},
			"slug":        {"general"},
			"description": {"General discussion"},
			"is_visible":  {"1"},
		}
		if rec := admin.postFormWithoutToken("/admin/categories", createValues); rec.Code != http.StatusForbidden {
			t.Fatalf("category create without CSRF status = %d, want 403", rec.Code)
		}
		rec = admin.postForm("/admin/categories", createValues)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/categories" {
			t.Fatalf("category create status = %d location = %q", rec.Code, rec.Header().Get("Location"))
		}
		catGeneral, err := fx.store.GetCategoryBySlug(ctx, "general")
		if err != nil {
			t.Fatalf("GetCategoryBySlug general: %v", err)
		}
		rec = admin.get("/admin/categories")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET categories after create status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(),
			"Category created.",
			"General",
			"General discussion",
			"Visible",
			"0 forums",
			`href="/admin/categories/`+strconv.FormatInt(catGeneral.ID, 10)+`/edit"`,
			`action="/admin/categories/`+strconv.FormatInt(catGeneral.ID, 10)+`/delete"`,
		)

		rec = admin.postForm("/admin/categories", url.Values{"title": {" "}, "slug": {"bad"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("empty category title status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a title.")
		rec = admin.postForm("/admin/categories", url.Values{"title": {"Duplicate"}, "slug": {"general"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("duplicate category slug status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "A category with this slug already exists.")

		rec = admin.postForm("/admin/categories", url.Values{"title": {"News"}, "slug": {"news"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("hidden category create status = %d, body = %s", rec.Code, rec.Body.String())
		}
		catNews, err := fx.store.GetCategoryBySlug(ctx, "news")
		if err != nil {
			t.Fatal(err)
		}
		if catNews.IsVisible {
			t.Fatal("category created without visibility checkbox is visible")
		}

		rec = admin.get("/admin/categories/" + strconv.FormatInt(catGeneral.ID, 10) + "/edit")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET category edit status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(),
			`id="edit-category-form"`,
			`action="/admin/categories/`+strconv.FormatInt(catGeneral.ID, 10)+`"`,
			"General discussion",
			"Save category",
			"Cancel",
		)
		if rec := admin.get("/admin/categories/999999/edit"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET missing category edit status = %d, want 404", rec.Code)
		}

		updateValues := url.Values{
			"title":       {"General Updated"},
			"slug":        {"general-updated"},
			"description": {"Updated description"},
		}
		if rec := admin.postForm("/admin/categories/"+strconv.FormatInt(catGeneral.ID, 10), updateValues); rec.Code != http.StatusSeeOther {
			t.Fatalf("category update status = %d, body = %s", rec.Code, rec.Body.String())
		}
		updated, err := fx.store.GetCategoryByID(ctx, catGeneral.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Title != "General Updated" || updated.Slug != "general-updated" ||
			updated.Description != "Updated description" || updated.IsVisible {
			t.Fatalf("updated category = %+v", updated)
		}
		rec = admin.postForm("/admin/categories/"+strconv.FormatInt(catGeneral.ID, 10), url.Values{
			"title": {"Conflict"}, "slug": {"news"}, "is_visible": {"1"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("category update duplicate slug status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "A category with this slug already exists.")

		if rec := admin.postForm("/admin/categories/"+strconv.FormatInt(catNews.ID, 10)+"/move", url.Values{"direction": {"up"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("category move status = %d, body = %s", rec.Code, rec.Body.String())
		}
		categories, err := fx.store.ListCategories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(categories) != 2 || categories[0].ID != catNews.ID || categories[1].ID != catGeneral.ID {
			t.Fatalf("categories after HTTP move = %+v", categories)
		}
		if rec := admin.postForm("/admin/categories/"+strconv.FormatInt(catNews.ID, 10)+"/move", url.Values{"direction": {"sideways"}}); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid category move status = %d, want 400", rec.Code)
		}

		blocking, err := fx.store.CreateForum(ctx, store.Forum{
			CategoryID: catGeneral.ID, Title: "Blocking", Slug: "blocking",
		})
		if err != nil {
			t.Fatal(err)
		}
		catPath := "/admin/categories/" + strconv.FormatInt(catGeneral.ID, 10)
		rec = admin.postForm(catPath+"/delete", nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("delete non-empty category status = %d, want 409", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Category is not empty")
		if rec := admin.postForm("/admin/forums/"+strconv.FormatInt(blocking.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("delete blocking forum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := admin.postForm(catPath+"/delete", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("delete empty category status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if _, err := fx.store.GetCategoryByID(ctx, catGeneral.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted category lookup error = %v, want ErrNotFound", err)
		}
		if rec := admin.postForm(catPath+"/delete", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("delete missing category status = %d, want 404", rec.Code)
		}
	})
}

func TestAdminForumHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		admin, adminID := loginHTTPAdmin(t, fx)
		ctx := context.Background()

		for _, values := range []url.Values{
			{"title": {"First"}, "slug": {"first"}, "is_visible": {"1"}},
			{"title": {"Second"}, "slug": {"second"}, "is_visible": {"1"}},
		} {
			if rec := admin.postForm("/admin/categories", values); rec.Code != http.StatusSeeOther {
				t.Fatalf("create category %v status = %d, body = %s", values, rec.Code, rec.Body.String())
			}
		}
		catFirst, err := fx.store.GetCategoryBySlug(ctx, "first")
		if err != nil {
			t.Fatal(err)
		}
		catFirstValue := strconv.FormatInt(catFirst.ID, 10)

		rec := admin.get("/admin/forums")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/forums status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("forums Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			"Forums",
			"New forum",
			`id="create-forum-form"`,
			`action="/admin/forums"`,
			`name="category_id"`,
			`name="parent_forum_id"`,
			`None (top-level forum)`,
			`name="is_private"`,
			`name="is_archived"`,
			`name="csrf_token"`,
			`value="`+catFirstValue+`"`,
			"No forums in this category yet.",
		)

		createPublic := url.Values{
			"category_id": {catFirstValue},
			"title":       {"General Discussion"},
			"description": {" Chat "},
		}
		if rec := admin.postFormWithoutToken("/admin/forums", createPublic); rec.Code != http.StatusForbidden {
			t.Fatalf("forum create without CSRF status = %d, want 403", rec.Code)
		}
		if rec := admin.postForm("/admin/forums", createPublic); rec.Code != http.StatusSeeOther {
			t.Fatalf("create public forum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		general, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "general-discussion")
		if err != nil {
			t.Fatalf("GetForum general-discussion: %v", err)
		}
		permissions, err := fx.store.ListForumPermissions(ctx, general.ID)
		if err != nil || len(permissions) != 5 {
			t.Fatalf("public forum permissions = %+v, %v, want 5", permissions, err)
		}

		if rec := admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "title": {"Staff Room"}, "slug": {"staff"}, "is_private": {"1"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create private forum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		private, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "staff")
		if err != nil {
			t.Fatal(err)
		}
		privatePermissions, err := fx.store.ListForumPermissions(ctx, private.ID)
		if err != nil || len(privatePermissions) != 0 {
			t.Fatalf("private forum permissions = %+v, %v, want none", privatePermissions, err)
		}
		if rec := admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "title": {"Second"}, "slug": {"second"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create second forum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		second, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "second")
		if err != nil {
			t.Fatal(err)
		}

		if rec := admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "parent_forum_id": {strconv.FormatInt(general.ID, 10)}, "title": {"Subforum"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create subforum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		sub, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "subforum")
		if err != nil {
			t.Fatal(err)
		}
		if sub.ParentForumID == nil || *sub.ParentForumID != general.ID {
			t.Fatalf("subforum parent = %+v", sub.ParentForumID)
		}
		rec = admin.get("/admin/forums")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET forums after create status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(),
			"Forum created.",
			"General Discussion",
			"Staff Room",
			"Subforum of General Discussion",
			`href="/admin/forums/`+strconv.FormatInt(general.ID, 10)+`/edit"`,
		)
		guest := newAccountClient(fx)
		categoryPage := guest.get(categoryHref(catFirst))
		if categoryPage.Code != http.StatusOK {
			t.Fatalf("guest category page status = %d", categoryPage.Code)
		}
		mustContainAll(t, categoryPage.Body.String(), "General Discussion", `class="sr-only">Subforum: </span>`, "forum-index-branch")
		categoryBody := categoryPage.Body.String()
		generalPos := strings.Index(categoryBody, `href="`+forumHref(general)+`"`)
		subPos := strings.Index(categoryBody, `href="`+forumHref(sub)+`"`)
		secondPos := strings.Index(categoryBody, `href="`+forumHref(second)+`"`)
		if generalPos < 0 || subPos <= generalPos || secondPos <= subPos {
			t.Fatalf("public forum ordering positions general=%d sub=%d second=%d, want parent before child before next root", generalPos, subPos, secondPos)
		}
		parentForumPage := guest.get(forumHref(sub))
		if parentForumPage.Code != http.StatusOK {
			t.Fatalf("guest subforum page status = %d, body = %s", parentForumPage.Code, parentForumPage.Body.String())
		}
		mustContainAll(t, parentForumPage.Body.String(),
			`<nav aria-label="Breadcrumb"`,
			`href="`+forumHref(general)+`"`,
			"Subforum",
		)

		rec = admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "title": {"Dup"}, "slug": {"staff"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("duplicate forum slug status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "A forum with this slug already exists in the category.")
		rec = admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "parent_forum_id": {strconv.FormatInt(sub.ID, 10)}, "title": {"Too Deep"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("grandchild forum status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Subforums are limited to two levels.")

		rec = admin.get("/admin/forums/" + strconv.FormatInt(general.ID, 10) + "/edit")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET forum edit status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(),
			`id="edit-forum-form"`,
			`action="/admin/forums/`+strconv.FormatInt(general.ID, 10)+`"`,
			"General Discussion",
			"Save forum",
		)
		if rec := admin.get("/admin/forums/999999/edit"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET missing forum edit status = %d, want 404", rec.Code)
		}
		rec = admin.postForm("/admin/forums/"+strconv.FormatInt(general.ID, 10), url.Values{
			"category_id": {catFirstValue}, "parent_forum_id": {strconv.FormatInt(sub.ID, 10)},
			"title": {"General Discussion"}, "slug": {"general-discussion"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("cycle forum update status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "A forum cannot be nested under itself or one of its descendants.")

		subValue := strconv.FormatInt(sub.ID, 10)
		if rec := admin.postForm("/admin/forums/"+subValue, url.Values{
			"category_id": {catFirstValue}, "parent_forum_id": {strconv.FormatInt(general.ID, 10)},
			"title": {"Subforum Renamed"}, "slug": {"subforum-renamed"}, "is_archived": {"1"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("archive subforum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		archivedSub, err := fx.store.GetForumByID(ctx, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if archivedSub.Title != "Subforum Renamed" || !archivedSub.IsArchived {
			t.Fatalf("archived subforum = %+v", archivedSub)
		}
		rec = admin.get("/admin/forums")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET forums after archive status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Subforum Renamed", "Archived", "Subforum of General Discussion")

		if rec := admin.postForm("/admin/forums/"+strconv.FormatInt(second.ID, 10)+"/move", url.Values{"direction": {"up"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("forum move status = %d, body = %s", rec.Code, rec.Body.String())
		}
		firstCategoryForums, err := fx.store.ListForumsByCategory(ctx, catFirst.ID)
		if err != nil {
			t.Fatal(err)
		}
		var topLevel []store.Forum
		for _, board := range firstCategoryForums {
			if board.ParentForumID == nil {
				topLevel = append(topLevel, board)
			}
		}
		if len(topLevel) != 3 || topLevel[0].ID != general.ID || topLevel[1].ID != second.ID || topLevel[2].ID != private.ID {
			t.Fatalf("top-level forums after HTTP move = %+v", topLevel)
		}

		rec = admin.postForm("/admin/forums/"+strconv.FormatInt(general.ID, 10)+"/delete", nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("delete forum with subforum status = %d, want 409", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Forum is not empty")
		if _, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID: private.ID, AuthorUserID: adminID, Title: "Stored topic", Slug: "stored-topic",
		}); err != nil {
			t.Fatal(err)
		}
		rec = admin.postForm("/admin/forums/"+strconv.FormatInt(private.ID, 10)+"/delete", nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("delete forum with topic status = %d, want 409", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Forum is not empty")

		if rec := admin.postForm("/admin/forums/"+subValue+"/delete", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("delete subforum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := admin.postForm("/admin/forums/"+strconv.FormatInt(general.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("delete general forum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if _, err := fx.store.GetForumByID(ctx, general.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted forum lookup error = %v, want ErrNotFound", err)
		}
		if rec := admin.postForm("/admin/forums/"+strconv.FormatInt(general.ID, 10)+"/delete", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("delete missing forum status = %d, want 404", rec.Code)
		}
		if rec := admin.postForm("/admin/forums/"+strconv.FormatInt(general.ID, 10)+"/move", url.Values{"direction": {"up"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("move missing forum status = %d, want 404", rec.Code)
		}

		// Subforum topic breadcrumbs include the parent forum.
		if rec := admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "title": {"Breadcrumb Parent"}, "slug": {"breadcrumb-parent"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create breadcrumb parent status = %d, body = %s", rec.Code, rec.Body.String())
		}
		breadcrumbParent, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "breadcrumb-parent")
		if err != nil {
			t.Fatal(err)
		}
		if rec := admin.postForm("/admin/forums", url.Values{
			"category_id": {catFirstValue}, "parent_forum_id": {strconv.FormatInt(breadcrumbParent.ID, 10)},
			"title": {"Breadcrumb Sub"}, "slug": {"breadcrumb-sub"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create breadcrumb subforum status = %d, body = %s", rec.Code, rec.Body.String())
		}
		breadcrumbSub, err := fx.store.GetForumByCategoryAndSlug(ctx, catFirst.ID, "breadcrumb-sub")
		if err != nil {
			t.Fatal(err)
		}
		subTopic, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID: breadcrumbSub.ID, AuthorUserID: adminID, Title: "Sub topic", Slug: "sub-topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		subTopicPage := guest.get(topicHref(subTopic))
		if subTopicPage.Code != http.StatusOK {
			t.Fatalf("guest subforum topic page status = %d, body = %s", subTopicPage.Code, subTopicPage.Body.String())
		}
		mustContainAll(t, subTopicPage.Body.String(),
			`<nav aria-label="Breadcrumb"`,
			`href="`+forumHref(breadcrumbParent)+`"`,
			"Sub topic",
		)
	})
}
