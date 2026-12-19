package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/store"
)

func testAdminGroupHTTPFlow(t *testing.T, fx *accountFixture) {
	t.Helper()
	admin, _ := loginHTTPAdmin(t, fx)
	ctx := context.Background()
	guest := newAccountClient(fx)

	if rec := guest.get("/admin/groups"); rec.Code != http.StatusForbidden {
		t.Fatalf("guest GET /admin/groups status = %d, want 403", rec.Code)
	}
	if rec := guest.postForm("/admin/groups", url.Values{"name": {"Guest group"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("guest POST /admin/groups status = %d, want 403", rec.Code)
	}
	sendMalformedForm := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		admin.ensureCSRF()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", admin.csrfToken)
		return admin.serve(req)
	}
	globalForm := func(permissions ...string) url.Values {
		values := url.Values{"global_permissions_submitted": {"1"}}
		if len(permissions) > 0 {
			values["permissions"] = permissions
		}
		return values
	}

	rec := admin.get("/admin/groups")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/groups status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
		t.Fatalf("groups Cache-Control = %q, want %q", got, accountPageCacheControl)
	}
	assertDocumentNonce(t, rec)
	mustContainAll(t, rec.Body.String(),
		"<h1", "Groups",
		"New group",
		`id="create-group-form"`,
		`action="/admin/groups"`,
		`name="name"`,
		`name="slug"`,
		`name="description"`,
		`name="csrf_token"`,
		"Administrators",
		"Guests",
		"System",
	)

	createValues := url.Values{
		"name":        {"Contributors"},
		"description": {"Community contributors"},
	}
	if rec := admin.postFormWithoutToken("/admin/groups", createValues); rec.Code != http.StatusForbidden {
		t.Fatalf("group create without CSRF status = %d, want 403", rec.Code)
	}
	rec = admin.postForm("/admin/groups", createValues)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/groups" {
		t.Fatalf("group create status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	contributors, err := fx.store.GetGroupBySlug(ctx, "contributors")
	if err != nil {
		t.Fatalf("GetGroupBySlug contributors: %v", err)
	}
	if contributors.IsSystem || contributors.Name != "Contributors" || contributors.Description != "Community contributors" {
		t.Fatalf("created group = %+v", contributors)
	}

	rec = admin.get("/admin/groups")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET groups after create status = %d", rec.Code)
	}
	mustContainAll(t, rec.Body.String(),
		"Group created.",
		"Contributors",
		"Community contributors",
		`href="/admin/groups/`+strconv.FormatInt(contributors.ID, 10)+`/edit"`,
		`href="/admin/groups/`+strconv.FormatInt(contributors.ID, 10)+`/permissions"`,
		`action="/admin/groups/`+strconv.FormatInt(contributors.ID, 10)+`/delete"`,
	)
	rec = admin.postForm("/admin/groups", url.Values{"name": {"contributors"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate group name status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "A group with this name already exists.")
	rec = admin.postForm("/admin/groups", url.Values{"name": {" "}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blank group name status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "Enter a group name.")

	editPath := "/admin/groups/" + strconv.FormatInt(contributors.ID, 10) + "/edit"
	rec = admin.get(editPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET group edit status = %d, body = %s", rec.Code, rec.Body.String())
	}
	mustContainAll(t, rec.Body.String(),
		`id="edit-group-form"`,
		`action="/admin/groups/`+strconv.FormatInt(contributors.ID, 10)+`"`,
		`id="global-permissions-form"`,
		`id="add-member-form"`,
		"Save group",
		"Save global permissions",
		"Open forum permission matrix",
		"No members yet.",
	)
	if rec := admin.get("/admin/groups/999999/edit"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing group edit status = %d, want 404", rec.Code)
	}

	rec = admin.postForm("/admin/groups/"+strconv.FormatInt(contributors.ID, 10), url.Values{
		"name": {"Contributors Team"}, "slug": {"contributors-team"}, "description": {"Updated"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != editPath {
		t.Fatalf("group update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	updated, err := fx.store.GetGroupByID(ctx, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Contributors Team" || updated.Slug != "contributors-team" || updated.Description != "Updated" {
		t.Fatalf("updated group = %+v", updated)
	}

	guests, err := fx.store.GetGroupBySlug(ctx, "guests")
	if err != nil {
		t.Fatal(err)
	}
	rec = admin.postForm("/admin/groups/"+strconv.FormatInt(guests.ID, 10), url.Values{
		"name": {"Guests"}, "slug": {"not-guests"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("system slug change status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "System group slugs cannot be changed.")
	rec = admin.postForm("/admin/groups/"+strconv.FormatInt(guests.ID, 10)+"/delete", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete system group status = %d, want 409", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "System group cannot be deleted")

	globalPath := "/admin/groups/" + strconv.FormatInt(contributors.ID, 10) + "/global-permissions"
	rec = admin.postForm(globalPath, globalForm("view_members", "use_pm"))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != editPath {
		t.Fatalf("global permission update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	globalPerms, err := fx.store.ListGlobalPermissions(ctx, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalPerms) != 2 || globalPerms[0] != "use_pm" || globalPerms[1] != "view_members" {
		t.Fatalf("global permissions after HTTP update = %v", globalPerms)
	}
	rec = admin.get(editPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET group edit after global update status = %d", rec.Code)
	}
	mustContainAll(t, rec.Body.String(),
		"Global permissions updated.",
		`value="view_members"`,
		`value="use_pm"`,
	)
	rec = admin.postForm(globalPath, globalForm("bogus"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid global permission status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "Choose only valid global permissions.")
	rec = sendMalformedForm(globalPath, "global_permissions_submitted=1&permissions=%zz")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed global permission status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "The submitted form could not be parsed.")
	globalPerms, err = fx.store.ListGlobalPermissions(ctx, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalPerms) != 2 {
		t.Fatalf("global permissions after malformed form = %v, want unchanged 2", globalPerms)
	}
	admin.ensureCSRF()
	req := httptest.NewRequest(http.MethodPost, globalPath, strings.NewReader(`{"permissions":["use_pm"]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", admin.csrfToken)
	rec = admin.serve(req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported global form content type status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "The submitted form could not be parsed.")
	rec = admin.postForm(globalPath, url.Values{"permissions": {"search"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing global form marker status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "The submitted form is incomplete.")
	oversized := "global_permissions_submitted=1&permissions=search&padding=" + strings.Repeat("a", maxAdminGroupFormBytes+1)
	rec = sendMalformedForm(globalPath, oversized)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized global form status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "The submitted form could not be parsed.")
	admin.ensureCSRF()
	oversizedTokenForm := globalForm("search")
	oversizedTokenForm.Set("csrf_token", admin.csrfToken)
	oversizedTokenForm.Set("padding", strings.Repeat("a", maxAdminGroupFormBytes+1))
	rec = admin.postFormValues(globalPath, oversizedTokenForm)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("oversized form-token global form status = %d, want 403", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "invalid csrf token")
	globalPerms, err = fx.store.ListGlobalPermissions(ctx, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalPerms) != 2 {
		t.Fatalf("global permissions after rejected forms = %v, want unchanged 2", globalPerms)
	}
	// An intentional empty submission still clears global permissions.
	if rec := admin.postForm(globalPath, globalForm()); rec.Code != http.StatusSeeOther {
		t.Fatalf("clear global permissions status = %d body = %s", rec.Code, rec.Body.String())
	}
	if globalPerms, err = fx.store.ListGlobalPermissions(ctx, contributors.ID); err != nil || len(globalPerms) != 0 {
		t.Fatalf("cleared global permissions = %v, %v", globalPerms, err)
	}
	if rec := admin.postForm(globalPath, globalForm("view_members", "use_pm")); rec.Code != http.StatusSeeOther {
		t.Fatalf("restore global permissions status = %d body = %s", rec.Code, rec.Body.String())
	}

	groupUser := fx.registerUser(t, "group-member@example.com", "groupmember", "TestPassword123!", true)
	registered, err := fx.store.GetGroupBySlug(ctx, "registered")
	if err != nil {
		t.Fatal(err)
	}
	groupClient := loginAccountClient(t, fx, "group-member@example.com", "TestPassword123!")
	groups, err := fx.store.ListUserGroups(ctx, string(groupUser.User.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !groupContainsSlug(groups, registered.Slug) {
		t.Fatalf("login defaults did not add registered group: %+v", groups)
	}
	registeredRemovePath := "/admin/groups/" + strconv.FormatInt(registered.ID, 10) + "/members/" + string(groupUser.User.ID) + "/remove"
	rec = admin.postForm(registeredRemovePath, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove registered membership status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec := groupClient.postForm("/logout", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("member logout status = %d body = %s", rec.Code, rec.Body.String())
	}
	_ = loginAccountClient(t, fx, "group-member@example.com", "TestPassword123!")
	groups, err = fx.store.ListUserGroups(ctx, string(groupUser.User.ID))
	if err != nil {
		t.Fatal(err)
	}
	if groupContainsSlug(groups, registered.Slug) {
		t.Fatalf("removed registered membership was restored on login: %+v", groups)
	}
	memberPath := "/admin/groups/" + strconv.FormatInt(contributors.ID, 10) + "/members"
	rec = admin.postForm(memberPath, url.Values{"user": {"groupmember"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != editPath {
		t.Fatalf("add group member status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	groups, err = fx.store.ListUserGroups(ctx, string(groupUser.User.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].ID != contributors.ID {
		t.Fatalf("member groups after add = %+v", groups)
	}
	removePath := "/admin/groups/" + strconv.FormatInt(contributors.ID, 10) + "/members/" + string(groupUser.User.ID) + "/remove"
	rec = admin.get(editPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET group edit after member add status = %d", rec.Code)
	}
	mustContainAll(t, rec.Body.String(),
		"Member added.",
		"groupmember",
		"group-member@example.com",
		`action="`+removePath+`"`,
	)
	rec = admin.postForm(memberPath, url.Values{"user": {"ghost-user"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("add missing group member status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "User not found.", `value="ghost-user"`)

	if rec := admin.postForm(removePath, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != editPath {
		t.Fatalf("remove group member status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	groups, err = fx.store.ListUserGroups(ctx, string(groupUser.User.ID))
	if err != nil || len(groups) != 0 {
		t.Fatalf("member groups after remove = %+v, %v", groups, err)
	}
	if rec := admin.postForm(removePath, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("remove missing group member status = %d, want 404", rec.Code)
	}

	admins, err := fx.store.GetGroupBySlug(ctx, "administrators")
	if err != nil {
		t.Fatal(err)
	}
	adminMemberPath := "/admin/groups/" + strconv.FormatInt(admins.ID, 10) + "/members"
	if rec := admin.postForm(adminMemberPath, url.Values{"user": {string(groupUser.User.ID)}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("add administrators member status = %d body = %s", rec.Code, rec.Body.String())
	}
	state, err := fx.store.GetUserAuthState(ctx, string(groupUser.User.ID))
	if err != nil || state.Role != string(core.RoleAdmin) {
		t.Fatalf("promoted member state = %+v, %v", state, err)
	}
	adminRemovePath := adminMemberPath + "/" + string(groupUser.User.ID) + "/remove"
	if rec := admin.postForm(adminRemovePath, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("remove administrators member status = %d body = %s", rec.Code, rec.Body.String())
	}
	state, err = fx.store.GetUserAuthState(ctx, string(groupUser.User.ID))
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("demoted member state = %+v, %v", state, err)
	}

	category, err := fx.store.CreateCategory(ctx, store.Category{Title: "General", Slug: "general", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	publicForum, err := fx.store.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Public Forum", Slug: "public-forum"})
	if err != nil {
		t.Fatal(err)
	}
	staffForum, err := fx.store.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Staff Forum", Slug: "staff-forum"})
	if err != nil {
		t.Fatal(err)
	}
	permissionsPath := "/admin/groups/" + strconv.FormatInt(contributors.ID, 10) + "/permissions"
	rec = admin.get(permissionsPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET forum permissions status = %d, body = %s", rec.Code, rec.Body.String())
	}
	mustContainAll(t, rec.Body.String(),
		"Forum permissions: Contributors Team",
		`id="forum-permissions-form"`,
		"Public Forum",
		"Staff Forum",
		`name="grant"`,
		`name="forum_id"`,
		`name="forum_permissions_submitted" value="1"`,
		fmt.Sprintf(`name="forum_id" value="%d"`, publicForum.ID),
		fmt.Sprintf(`name="forum_id" value="%d"`, staffForum.ID),
		fmt.Sprintf(`value="%d:view"`, publicForum.ID),
		fmt.Sprintf(`value="%d:post_topic"`, publicForum.ID),
		fmt.Sprintf(`value="%d:moderate"`, staffForum.ID),
		"Save forum permissions",
	)
	grants := url.Values{
		"forum_permissions_submitted": {"1"},
		"forum_id": {
			strconv.FormatInt(publicForum.ID, 10),
			strconv.FormatInt(staffForum.ID, 10),
		},
		"grant": {
			fmt.Sprintf("%d:view", publicForum.ID),
			fmt.Sprintf("%d:reply", publicForum.ID),
			fmt.Sprintf("%d:moderate", staffForum.ID),
		},
	}
	rec = admin.postForm(permissionsPath, grants)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != permissionsPath {
		t.Fatalf("forum permissions update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	rows, err := fx.store.ListForumPermissionsByGroup(ctx, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("forum permissions after HTTP update = %+v", rows)
	}
	rec = admin.postForm(permissionsPath, url.Values{
		"forum_permissions_submitted": {"1"},
		"forum_id":                    {strconv.FormatInt(publicForum.ID, 10), strconv.FormatInt(staffForum.ID, 10)},
		"grant":                       {"bad-grant"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid forum grant status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "Choose only valid forum permissions.")
	malformed := fmt.Sprintf("forum_permissions_submitted=1&forum_id=%d&forum_id=%d&grant=%%zz", publicForum.ID, staffForum.ID)
	rec = sendMalformedForm(permissionsPath, malformed)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed forum grant status = %d, want 400", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "The submitted form could not be parsed.")
	rows, err = fx.store.ListForumPermissionsByGroup(ctx, contributors.ID)
	if err != nil || len(rows) != 3 {
		t.Fatalf("forum permissions after malformed form = %+v, %v, want unchanged 3", rows, err)
	}
	replaceValues := url.Values{
		"forum_permissions_submitted": {"1"},
		"forum_id":                    {strconv.FormatInt(publicForum.ID, 10), strconv.FormatInt(staffForum.ID, 10)},
		"grant":                       {fmt.Sprintf("%d:view", staffForum.ID)},
	}
	rec = admin.postForm(permissionsPath, replaceValues)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("replace forum permissions status = %d body = %s", rec.Code, rec.Body.String())
	}
	rows, err = fx.store.ListForumPermissionsByGroup(ctx, contributors.ID)
	if err != nil || len(rows) != 1 || rows[0].ForumID != staffForum.ID || rows[0].Permission != "view" {
		t.Fatalf("replaced forum permissions = %+v, %v", rows, err)
	}
	rec = admin.get(permissionsPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET forum permissions after update status = %d", rec.Code)
	}
	mustContainAll(t, rec.Body.String(), "Forum permissions updated.", `value="`+strconv.FormatInt(staffForum.ID, 10)+`:view"`)

	if _, err := fx.store.CreateForum(ctx, store.Forum{
		CategoryID: category.ID, Title: "Extra Forum", Slug: "extra-forum",
	}); err != nil {
		t.Fatal(err)
	}
	rec = admin.postForm(permissionsPath, replaceValues)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale forum permissions status = %d, want 409 body = %s", rec.Code, rec.Body.String())
	}
	mustContainAll(t, rec.Body.String(), "The set of forums changed since this page was loaded.")
	rows, err = fx.store.ListForumPermissionsByGroup(ctx, contributors.ID)
	if err != nil || len(rows) != 1 || rows[0].ForumID != staffForum.ID || rows[0].Permission != "view" {
		t.Fatalf("forum permissions after stale HTTP save = %+v, %v", rows, err)
	}

	if rec := admin.get("/admin/groups/999999/permissions"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing group permissions status = %d, want 404", rec.Code)
	}
	if rec := admin.postForm("/admin/groups/999999/members", url.Values{"user": {"groupmember"}}); rec.Code != http.StatusNotFound {
		t.Fatalf("POST missing group member status = %d, want 404", rec.Code)
	}
	if rec := admin.postForm("/admin/groups/"+strconv.FormatInt(contributors.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("delete custom group status = %d body = %s", rec.Code, rec.Body.String())
	}
	if _, err := fx.store.GetGroupByID(ctx, contributors.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted group lookup error = %v, want ErrNotFound", err)
	}
	rec = admin.get("/admin/groups")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET groups after delete status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Contributors Team") {
		t.Fatal("deleted group still listed")
	}
}

func TestAdminGroupHTTPFlowSQLite(t *testing.T) {
	testAdminGroupHTTPFlow(t, newAccountFixture(t))
}

func TestAdminGroupHTTPFlowPostgres(t *testing.T) {
	testAdminGroupHTTPFlow(t, newAccountFixturePostgres(t))
}

func groupContainsSlug(groups []store.Group, slug string) bool {
	for _, group := range groups {
		if group.Slug == slug {
			return true
		}
	}
	return false
}
