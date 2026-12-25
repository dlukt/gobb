package admin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

type groupAdminFixture struct {
	h            *testdb.Harness
	st           store.Store
	svc          *admin.GroupService
	board        *admin.BoardService
	admin        *auth.Viewer
	member       *auth.Viewer
	adminID      string
	memberID     string
	memberEmail  string
	memberName   string
	second       store.UserAccount
	secondViewer *auth.Viewer
}

func newGroupAdminFixture(t *testing.T, h *testdb.Harness) *groupAdminFixture {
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
	registered, err := st.GetGroupBySlug(ctx, "registered")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, h.UserID, registered.ID); err != nil {
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{
		ID: core.ID(h.UserID), Username: "admin", Role: core.RoleAdmin, IsVerified: true,
	}}
	target, err := h.Auth.Register(ctx, core.RegisterCommand{
		Email:    "target@example.com",
		Username: "targetuser",
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("register target: %v", err)
	}
	if err := st.EnsureUserGroup(ctx, string(target.User.ID), registered.ID); err != nil {
		t.Fatal(err)
	}
	memberViewer := &auth.Viewer{User: &core.UserPublic{
		ID: target.User.ID, Username: target.User.Username, Role: core.RoleUser,
	}}
	second, err := h.Auth.Register(ctx, core.RegisterCommand{
		Email:    "second@example.com",
		Username: "seconduser",
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("register second: %v", err)
	}
	return &groupAdminFixture{
		h:            h,
		st:           st,
		svc:          admin.NewGroupService(st, h.Auth),
		board:        admin.NewBoardService(st),
		admin:        adminViewer,
		member:       memberViewer,
		adminID:      h.UserID,
		memberID:     string(target.User.ID),
		memberEmail:  target.User.Email,
		memberName:   target.User.Username,
		second:       store.UserAccount{ID: string(second.User.ID), Username: second.User.Username, Email: second.User.Email, Role: string(second.User.Role)},
		secondViewer: &auth.Viewer{User: &core.UserPublic{ID: second.User.ID, Username: second.User.Username, Role: core.RoleUser}},
	}
}

func (fx *groupAdminFixture) groupBySlug(t *testing.T, slug string) store.Group {
	t.Helper()
	group, err := fx.st.GetGroupBySlug(context.Background(), slug)
	if err != nil {
		t.Fatalf("GetGroupBySlug(%q): %v", slug, err)
	}
	return group
}

func TestGroupCRUDAdminSQLite(t *testing.T) {
	testGroupCRUDAdmin(t, testdb.NewSQLite(t))
}

func TestGroupCRUDAdminPostgres(t *testing.T) {
	testGroupCRUDAdmin(t, testdb.NewPostgres(t))
}

func testGroupCRUDAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)

	if _, err := fx.svc.ListGroups(ctx, fx.member); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListGroups error = %v, want ErrForbidden", err)
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.member, admin.GroupInput{Name: "No"}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member CreateGroup error = %v, want ErrForbidden", err)
	}

	contributors, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{
		Name: " Contributors ", Description: " Community contributors ",
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if contributors.ID == 0 || contributors.Name != "Contributors" || contributors.Slug != "contributors" ||
		contributors.Description != "Community contributors" || contributors.IsSystem {
		t.Fatalf("created group = %+v", contributors)
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "contributors"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "name" {
		t.Fatalf("duplicate name error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Other", Slug: "contributors"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("duplicate slug error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "   "}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "name" {
		t.Fatalf("blank name error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Bad", Slug: "Bad Slug"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("invalid slug error = %v (field %q)", err, boardValidationField(err))
	}
	reviewers, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Reviewers", Slug: "reviewers"})
	if err != nil {
		t.Fatal(err)
	}

	guests := fx.groupBySlug(t, "guests")
	if _, err := fx.svc.UpdateGroup(ctx, fx.admin, guests.ID, admin.GroupInput{
		Name: guests.Name, Slug: "changed-guests", Description: "Updated guests",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("system slug update error = %v (field %q)", err, boardValidationField(err))
	}
	updatedGuests, err := fx.svc.UpdateGroup(ctx, fx.admin, guests.ID, admin.GroupInput{
		Name: guests.Name, Description: "Anonymous visitors updated",
	})
	if err != nil {
		t.Fatalf("UpdateGroup system description: %v", err)
	}
	if updatedGuests.Slug != "guests" || updatedGuests.Description != "Anonymous visitors updated" || !updatedGuests.IsSystem {
		t.Fatalf("updated system group = %+v", updatedGuests)
	}

	updatedContributors, err := fx.svc.UpdateGroup(ctx, fx.admin, contributors.ID, admin.GroupInput{
		Name: "Contributors Team", Description: "Updated",
	})
	if err != nil {
		t.Fatalf("UpdateGroup custom: %v", err)
	}
	if updatedContributors.Name != "Contributors Team" || updatedContributors.Slug != "contributors-team" ||
		updatedContributors.Description != "Updated" || updatedContributors.IsSystem {
		t.Fatalf("updated custom group = %+v", updatedContributors)
	}
	if _, err := fx.svc.UpdateGroup(ctx, fx.admin, contributors.ID, admin.GroupInput{
		Name: "guests", Slug: "contributors-team",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "name" {
		t.Fatalf("update duplicate name error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.UpdateGroup(ctx, fx.admin, contributors.ID, admin.GroupInput{
		Name: "Contributors Team", Slug: "reviewers",
	}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "slug" {
		t.Fatalf("update duplicate slug error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.UpdateGroup(ctx, fx.admin, 999999, admin.GroupInput{Name: "Missing"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update missing group error = %v, want ErrNotFound", err)
	}

	if err := fx.svc.DeleteGroup(ctx, fx.admin, guests.ID); !errors.Is(err, admin.ErrSystemGroup) {
		t.Fatalf("delete system group error = %v, want ErrSystemGroup", err)
	}
	if err := fx.svc.DeleteGroup(ctx, fx.admin, contributors.ID); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if _, err := fx.svc.GetGroup(ctx, fx.admin, contributors.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted group lookup error = %v, want ErrNotFound", err)
	}
	if err := fx.svc.DeleteGroup(ctx, fx.admin, contributors.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing group error = %v, want ErrNotFound", err)
	}

	creates := loadBoardAuditRows(t, h, admin.ActionGroupCreate)
	if len(creates) != 2 {
		t.Fatalf("group create audit rows = %+v, want 2", creates)
	}
	for _, row := range creates {
		if row.ActorUserID != fx.adminID || row.TargetType != "group" || row.TargetID == "" {
			t.Fatalf("group create audit row = %+v", row)
		}
	}
	updates := loadBoardAuditRows(t, h, admin.ActionGroupUpdate)
	if len(updates) != 2 {
		t.Fatalf("group update audit rows = %+v, want 2", updates)
	}
	if metadata := boardAuditMetadata(t, updates[0].Metadata); metadata["slug"] != "guests" {
		t.Fatalf("system update metadata = %#v", metadata)
	}
	if metadata := boardAuditMetadata(t, updates[1].Metadata); metadata["previous_name"] != "Contributors" || metadata["slug"] != "contributors-team" {
		t.Fatalf("custom update metadata = %#v", metadata)
	}
	deletes := loadBoardAuditRows(t, h, admin.ActionGroupDelete)
	if len(deletes) != 1 || deletes[0].TargetID != fmt.Sprintf("%d", contributors.ID) {
		t.Fatalf("group delete audit rows = %+v", deletes)
	}
	if metadata := boardAuditMetadata(t, deletes[0].Metadata); metadata["slug"] != "contributors-team" {
		t.Fatalf("group delete metadata = %#v", metadata)
	}

	// A stale admin viewer cannot mutate groups.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Stale"}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale CreateGroup error = %v, want ErrForbidden", err)
	}
	if _, err := fx.st.GetGroupBySlug(ctx, "stale"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale admin created group: %v", err)
	}
	_ = reviewers
}

func TestGroupPermissionsAndResolutionSQLite(t *testing.T) {
	testGroupPermissionsAndResolution(t, testdb.NewSQLite(t))
}

func TestGroupPermissionsAndResolutionPostgres(t *testing.T) {
	testGroupPermissionsAndResolution(t, testdb.NewPostgres(t))
}

func testGroupPermissionsAndResolution(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	registered := fx.groupBySlug(t, "registered")
	guests := fx.groupBySlug(t, "guests")
	contributors, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Contributors"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.st.EnsureUserGroup(ctx, fx.memberID, contributors.ID); err != nil {
		t.Fatal(err)
	}
	if err := fx.st.EnsureUserGroup(ctx, fx.second.ID, contributors.ID); err != nil {
		t.Fatal(err)
	}
	category, err := fx.st.CreateCategory(ctx, store.Category{Title: "General", Slug: "general", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	public, err := fx.st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Public", Slug: "public"})
	if err != nil {
		t.Fatal(err)
	}
	staff, err := fx.st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Staff", Slug: "staff"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.st.EnsureForumPermission(ctx, public.ID, guests.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}
	if err := fx.st.EnsureForumPermission(ctx, public.ID, registered.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}

	authorizer := forum.NewAuthorizer(fx.st)
	registeredViewer := fx.member
	memberViewer := fx.secondViewer
	guestViewer := &auth.Viewer{}

	if ok, err := authorizer.Can(ctx, guestViewer, public.ID, forum.PermissionView); err != nil || !ok {
		t.Fatalf("initial guest view public = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, public.ID, forum.PermissionReply); err != nil || ok {
		t.Fatalf("initial registered reply public = %t, %v, want false", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, staff.ID, forum.PermissionView); err != nil || ok {
		t.Fatalf("initial registered view staff = %t, %v, want false", ok, err)
	}

	allForums := []int64{public.ID, staff.ID}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			public.ID: {forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply},
			staff.ID:  {forum.PermissionView},
		},
	}); err != nil {
		t.Fatalf("SetForumPermissions registered: %v", err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, public.ID, forum.PermissionReply); err != nil || !ok {
		t.Fatalf("updated registered reply public = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, public.ID, forum.PermissionPostTopic); err != nil || !ok {
		t.Fatalf("updated registered post_topic public = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, staff.ID, forum.PermissionView); err != nil || !ok {
		t.Fatalf("updated registered view staff = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, staff.ID, forum.PermissionModerate); err != nil || ok {
		t.Fatalf("updated registered moderate staff = %t, %v, want false", ok, err)
	}

	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			staff.ID: {forum.PermissionView, forum.PermissionModerate},
		},
	}); err != nil {
		t.Fatalf("replace SetForumPermissions registered: %v", err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, public.ID, forum.PermissionReply); err != nil || ok {
		t.Fatalf("removed registered reply public = %t, %v, want false", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, public.ID, forum.PermissionView); err != nil || ok {
		t.Fatalf("removed registered view public = %t, %v, want false", ok, err)
	}
	if ok, err := authorizer.Can(ctx, registeredViewer, staff.ID, forum.PermissionModerate); err != nil || !ok {
		t.Fatalf("updated registered moderate staff = %t, %v", ok, err)
	}

	// Union of grants across groups is reflected immediately.
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			public.ID: {forum.PermissionView, forum.PermissionAttach},
		},
	}); err != nil {
		t.Fatalf("SetForumPermissions contributors: %v", err)
	}
	if ok, err := authorizer.Can(ctx, memberViewer, public.ID, forum.PermissionAttach); err != nil || !ok {
		t.Fatalf("contributors attach public = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, memberViewer, public.ID, forum.PermissionReply); err != nil || ok {
		t.Fatalf("contributors reply public = %t, %v, want false", ok, err)
	}

	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			999999: {forum.PermissionView},
		},
	}); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("unknown forum permission error = %v, want ErrValidation", err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			public.ID: {forum.Permission("bogus")},
		},
	}); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("invalid forum permission error = %v, want ErrValidation", err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{public.ID},
		Grants: map[int64][]forum.Permission{
			staff.ID: {forum.PermissionView},
		},
	}); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("grant outside displayed forums error = %v, want ErrValidation", err)
	}

	// Global permissions replace and resolve through the authorizer.
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"use_pm", "view_members"}); err != nil {
		t.Fatalf("SetGlobalPermissions: %v", err)
	}
	perms, err := fx.svc.ListGlobalPermissions(ctx, fx.admin, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(perms) != 2 || perms[0] != "view_members" || perms[1] != "use_pm" {
		t.Fatalf("ListGlobalPermissions = %v", perms)
	}
	if ok, err := authorizer.CanGlobal(ctx, memberViewer, forum.GlobalPermissionUsePM); err != nil || !ok {
		t.Fatalf("contributors global use_pm = %t, %v", ok, err)
	}
	if ok, err := authorizer.CanGlobal(ctx, memberViewer, forum.GlobalPermissionSearch); err != nil || ok {
		t.Fatalf("contributors global search = %t, %v, want false", ok, err)
	}
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"search"}); err != nil {
		t.Fatalf("replace SetGlobalPermissions: %v", err)
	}
	if ok, err := authorizer.CanGlobal(ctx, memberViewer, forum.GlobalPermissionUsePM); err != nil || ok {
		t.Fatalf("removed contributors global use_pm = %t, %v, want false", ok, err)
	}
	if ok, err := authorizer.CanGlobal(ctx, memberViewer, forum.GlobalPermissionSearch); err != nil || !ok {
		t.Fatalf("updated contributors global search = %t, %v", ok, err)
	}
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"bogus"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "permissions" {
		t.Fatalf("invalid global permission error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.ListGlobalPermissions(ctx, fx.admin, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group global permissions error = %v, want ErrNotFound", err)
	}

	matrix, err := fx.svc.ForumMatrix(ctx, fx.admin, contributors.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(matrix.Forums) != 2 || !matrix.Granted[public.ID].Has(forum.PermissionAttach) ||
		matrix.Granted[staff.ID].Has(forum.PermissionView) {
		t.Fatalf("ForumMatrix = %+v", matrix)
	}

	globalAudit := loadBoardAuditRows(t, h, admin.ActionGroupGlobalPermissions)
	if len(globalAudit) != 2 {
		t.Fatalf("global permission audit rows = %+v, want 2", globalAudit)
	}
	if metadata := boardAuditMetadata(t, globalAudit[0].Metadata); !strings.Contains(fmt.Sprint(metadata["permissions"]), "view_members") {
		t.Fatalf("global permission metadata = %#v", metadata)
	}
	forumAudit := loadBoardAuditRows(t, h, admin.ActionGroupForumPermissions)
	if len(forumAudit) != 3 {
		t.Fatalf("forum permission audit rows = %+v, want 3", forumAudit)
	}

	// A stale matrix must not erase grants for a newly created forum.
	extra, err := fx.st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Extra", Slug: "extra"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.st.EnsureForumPermission(ctx, extra.ID, contributors.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			public.ID: {forum.PermissionView},
		},
	}); !errors.Is(err, admin.ErrForumMatrixStale) {
		t.Fatalf("stale matrix error = %v, want ErrForumMatrixStale", err)
	}
	if ok, err := authorizer.Can(ctx, memberViewer, public.ID, forum.PermissionAttach); err != nil || !ok {
		t.Fatalf("stale matrix changed existing grants: attach = %t, %v", ok, err)
	}
	if ok, err := authorizer.Can(ctx, memberViewer, extra.ID, forum.PermissionView); err != nil || !ok {
		t.Fatalf("stale matrix removed unseen forum grant: view = %t, %v", ok, err)
	}

	// A stale admin cannot change the matrix; audit revalidation rolls it back.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatal(err)
	}
	allForums = append(allForums, extra.ID)
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			public.ID: {forum.PermissionView},
		},
	}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale SetForumPermissions error = %v, want ErrForbidden", err)
	}
	if ok, err := authorizer.Can(ctx, memberViewer, public.ID, forum.PermissionAttach); err != nil || !ok {
		t.Fatalf("stale admin changed forum permissions: attach = %t, %v", ok, err)
	}
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"use_pm"}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale SetGlobalPermissions error = %v, want ErrForbidden", err)
	}
	if ok, err := authorizer.CanGlobal(ctx, memberViewer, forum.GlobalPermissionSearch); err != nil || !ok {
		t.Fatalf("stale admin changed global permissions: search = %t, %v", ok, err)
	}
}

func TestGroupMembershipAndRoleSyncSQLite(t *testing.T) {
	testGroupMembershipAndRoleSync(t, testdb.NewSQLite(t))
}

func TestGroupMembershipAndRoleSyncPostgres(t *testing.T) {
	testGroupMembershipAndRoleSync(t, testdb.NewPostgres(t))
}

func testGroupMembershipAndRoleSync(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	contributors, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Contributors"})
	if err != nil {
		t.Fatal(err)
	}
	admins := fx.groupBySlug(t, "administrators")

	if _, err := fx.svc.AddMember(ctx, fx.admin, contributors.ID, fx.memberName); err != nil {
		t.Fatalf("AddMember by username: %v", err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, contributors.ID, strings.ToUpper(fx.memberName)); err != nil {
		t.Fatalf("idempotent AddMember: %v", err)
	}
	members, err := fx.svc.ListGroupMembers(ctx, fx.admin, contributors.ID)
	if err != nil || len(members) != 1 || members[0].ID != fx.memberID {
		t.Fatalf("ListGroupMembers = %+v, %v", members, err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, contributors.ID, fx.second.Email); err != nil {
		t.Fatalf("AddMember by email: %v", err)
	}
	if err := fx.svc.RemoveMember(ctx, fx.admin, contributors.ID, fx.second.ID); err != nil {
		t.Fatalf("RemoveMember second: %v", err)
	}
	if err := fx.svc.RemoveMember(ctx, fx.admin, contributors.ID, fx.second.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second RemoveMember error = %v, want ErrNotFound", err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, contributors.ID, "missing-user"); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "user" {
		t.Fatalf("AddMember missing user error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, 999999, fx.memberName); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("AddMember missing group error = %v, want ErrNotFound", err)
	}

	// Adding to Administrators promotes the auth role atomically.
	if _, err := fx.svc.AddMember(ctx, fx.admin, admins.ID, fx.memberID); err != nil {
		t.Fatalf("AddMember administrators: %v", err)
	}
	state, err := fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleAdmin) {
		t.Fatalf("target auth state after admin add = %+v, %v", state, err)
	}
	groups, err := fx.st.ListUserGroups(ctx, fx.memberID)
	if err != nil || !groupListContains(groups, admins.Slug) {
		t.Fatalf("target groups after admin add = %+v, %v", groups, err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, admins.ID, fx.memberEmail); err != nil {
		t.Fatalf("idempotent AddMember administrators: %v", err)
	}

	if err := fx.svc.RemoveMember(ctx, fx.admin, admins.ID, fx.memberID); err != nil {
		t.Fatalf("RemoveMember administrators: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("target auth state after admin remove = %+v, %v", state, err)
	}
	groups, err = fx.st.ListUserGroups(ctx, fx.memberID)
	if err != nil || groupListContains(groups, admins.Slug) {
		t.Fatalf("target groups after admin remove = %+v, %v", groups, err)
	}

	// Setting the admin role ensures Administrators membership; setting user
	// removes it.
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); err != nil {
		t.Fatalf("SetUserRole admin: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.second.ID)
	if err != nil || state.Role != string(core.RoleAdmin) {
		t.Fatalf("second auth state after admin role = %+v, %v", state, err)
	}
	groups, err = fx.st.ListUserGroups(ctx, fx.second.ID)
	if err != nil || !groupListContains(groups, admins.Slug) {
		t.Fatalf("second groups after admin role = %+v, %v", groups, err)
	}
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleUser); err != nil {
		t.Fatalf("SetUserRole user: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.second.ID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("second auth state after user role = %+v, %v", state, err)
	}
	groups, err = fx.st.ListUserGroups(ctx, fx.second.ID)
	if err != nil || groupListContains(groups, admins.Slug) {
		t.Fatalf("second groups after user role = %+v, %v", groups, err)
	}
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.Role("owner")); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "role" {
		t.Fatalf("invalid role error = %v (field %q)", err, boardValidationField(err))
	}
	if err := fx.svc.SetUserRole(ctx, fx.admin, "00000000-0000-0000-0000-000000000000", core.RoleAdmin); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing user role error = %v, want ErrNotFound", err)
	}

	addAudit := loadBoardAuditRows(t, h, admin.ActionGroupMemberAdd)
	if len(addAudit) != 3 {
		t.Fatalf("member add audit rows = %+v, want 3 (idempotent calls are no-ops)", addAudit)
	}
	removeAudit := loadBoardAuditRows(t, h, admin.ActionGroupMemberRemove)
	if len(removeAudit) != 2 {
		t.Fatalf("member remove audit rows = %+v, want 2", removeAudit)
	}
	roleAudit := loadBoardAuditRows(t, h, admin.ActionUserRoleUpdate)
	if len(roleAudit) != 2 {
		t.Fatalf("role audit rows = %+v, want 2", roleAudit)
	}
	if metadata := boardAuditMetadata(t, addAudit[0].Metadata); metadata["role"] != "user" {
		t.Fatalf("custom group add metadata = %#v", metadata)
	}

	// Self-demotion records the audit and commits when another admin remains.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(fx.second.ID), core.RoleAdmin); err != nil {
		t.Fatalf("promote backup admin: %v", err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, admins.ID, fx.adminID); err != nil {
		t.Fatalf("add admin self membership: %v", err)
	}
	if err := fx.svc.RemoveMember(ctx, fx.admin, admins.ID, fx.adminID); err != nil {
		t.Fatalf("self removal from administrators: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.adminID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("admin self-demotion auth state = %+v, %v", state, err)
	}
	if len(loadBoardAuditRows(t, h, admin.ActionGroupMemberRemove)) != 3 {
		t.Fatal("self removal audit row was not committed")
	}
}

func groupListContains(groups []store.Group, slug string) bool {
	for _, group := range groups {
		if group.Slug == slug {
			return true
		}
	}
	return false
}

func TestGroupPermissionTransactionRollbackSQLite(t *testing.T) {
	testGroupPermissionTransactionRollback(t, testdb.NewSQLite(t))
}

func TestGroupPermissionTransactionRollbackPostgres(t *testing.T) {
	testGroupPermissionTransactionRollback(t, testdb.NewPostgres(t))
}

func testGroupPermissionTransactionRollback(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	contributors, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Contributors"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"search"}); err != nil {
		t.Fatal(err)
	}
	category, err := fx.st.CreateCategory(ctx, store.Category{Title: "General", Slug: "general", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	board, err := fx.st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "General", Slug: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{board.ID},
		Grants: map[int64][]forum.Permission{
			board.ID: {forum.PermissionView},
		},
	}); err != nil {
		t.Fatal(err)
	}

	installFailAuditTrigger(t, h)
	if _, err := fx.svc.SetGlobalPermissions(ctx, fx.admin, contributors.ID, []string{"use_pm"}); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
		t.Fatalf("SetGlobalPermissions audit failure error = %v", err)
	}
	perms, err := fx.st.ListGlobalPermissions(ctx, contributors.ID)
	if err != nil || len(perms) != 1 || perms[0] != "search" {
		t.Fatalf("global permissions after rollback = %v, %v", perms, err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, contributors.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{board.ID},
		Grants: map[int64][]forum.Permission{
			board.ID: {forum.PermissionReply},
		},
	}); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
		t.Fatalf("SetForumPermissions audit failure error = %v", err)
	}
	rows, err := fx.st.ListForumPermissionsByGroup(ctx, contributors.ID)
	if err != nil || len(rows) != 1 || rows[0].Permission != string(forum.PermissionView) {
		t.Fatalf("forum permissions after rollback = %+v, %v", rows, err)
	}
	if _, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Should Roll Back"}); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
		t.Fatalf("CreateGroup audit failure error = %v", err)
	}
	if _, err := fx.st.GetGroupBySlug(ctx, "should-roll-back"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("group after audit rollback = %v, want ErrNotFound", err)
	}
}

func TestGroupMembershipTransactionRollbackSQLite(t *testing.T) {
	testGroupMembershipTransactionRollback(t, testdb.NewSQLite(t))
}

func TestGroupMembershipTransactionRollbackPostgres(t *testing.T) {
	testGroupMembershipTransactionRollback(t, testdb.NewPostgres(t))
}

func testGroupMembershipTransactionRollback(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	admins := fx.groupBySlug(t, "administrators")
	installFailRoleUpdateTrigger(t, h)

	if _, err := fx.svc.AddMember(ctx, fx.admin, admins.ID, fx.memberID); err == nil || !strings.Contains(err.Error(), "role update failure injected") {
		t.Fatalf("AddMember role failure error = %v", err)
	}
	state, err := fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("auth state after role failure = %+v, %v", state, err)
	}
	groups, err := fx.st.ListUserGroups(ctx, fx.memberID)
	if err != nil || groupListContains(groups, admins.Slug) {
		t.Fatalf("groups after role failure = %+v, %v", groups, err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, admin.ActionGroupMemberAdd)

	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); err == nil || !strings.Contains(err.Error(), "role update failure injected") {
		t.Fatalf("SetUserRole role failure error = %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.second.ID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("second auth state after role failure = %+v, %v", state, err)
	}
	groups, err = fx.st.ListUserGroups(ctx, fx.second.ID)
	if err != nil || groupListContains(groups, admins.Slug) {
		t.Fatalf("second groups after role failure = %+v, %v", groups, err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, admin.ActionUserRoleUpdate)
}

func TestGroupMembershipStaleAdminSQLite(t *testing.T) {
	testGroupMembershipStaleAdmin(t, testdb.NewSQLite(t))
}

func TestGroupMembershipStaleAdminPostgres(t *testing.T) {
	testGroupMembershipStaleAdmin(t, testdb.NewPostgres(t))
}

func testGroupMembershipStaleAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	admins := fx.groupBySlug(t, "administrators")
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, admins.ID, fx.memberID); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale AddMember error = %v, want ErrForbidden", err)
	}
	state, err := fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("target role after stale add = %+v, %v", state, err)
	}
	groups, err := fx.st.ListUserGroups(ctx, fx.memberID)
	if err != nil || groupListContains(groups, admins.Slug) {
		t.Fatalf("target groups after stale add = %+v, %v", groups, err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, admin.ActionGroupMemberAdd)
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale SetUserRole error = %v, want ErrForbidden", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.second.ID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("second role after stale SetUserRole = %+v, %v", state, err)
	}
}

func TestForumPermissionMatrixStaleSQLite(t *testing.T) {
	testForumPermissionMatrixStale(t, testdb.NewSQLite(t))
}

func TestForumPermissionMatrixStalePostgres(t *testing.T) {
	testForumPermissionMatrixStale(t, testdb.NewPostgres(t))
}

func testForumPermissionMatrixStale(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	registered := fx.groupBySlug(t, "registered")
	category, err := fx.board.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "General", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "First", Slug: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{first.ID},
		Grants:   map[int64][]forum.Permission{first.ID: {forum.PermissionView}},
	}); err != nil {
		t.Fatal(err)
	}
	second, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "Second", Slug: "second"})
	if err != nil {
		t.Fatal(err)
	}
	secondDefaults, err := fx.st.ListForumPermissions(ctx, second.ID)
	if err != nil || len(secondDefaults) != 5 {
		t.Fatalf("second seeded permissions = %+v, %v, want 5", secondDefaults, err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{first.ID},
		Grants:   map[int64][]forum.Permission{first.ID: {forum.PermissionReply}},
	}); !errors.Is(err, admin.ErrForumMatrixStale) {
		t.Fatalf("stale matrix error = %v, want ErrForumMatrixStale", err)
	}
	firstPerms, err := fx.st.ListForumPermissions(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	hasViewOnly := false
	for _, row := range firstPerms {
		if row.GroupID == registered.ID && row.Permission == string(forum.PermissionView) {
			hasViewOnly = true
		}
		if row.GroupID == registered.ID && row.Permission != string(forum.PermissionView) {
			hasViewOnly = false
			break
		}
	}
	if !hasViewOnly {
		t.Fatalf("first permissions after stale save = %+v", firstPerms)
	}
	secondAfter, err := fx.st.ListForumPermissions(ctx, second.ID)
	if err != nil || len(secondAfter) != len(secondDefaults) {
		t.Fatalf("second permissions after stale save = %+v, %v, want %d", secondAfter, err, len(secondDefaults))
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{first.ID, second.ID},
		Grants:   map[int64][]forum.Permission{first.ID: {forum.PermissionReply}},
	}); err != nil {
		t.Fatalf("fresh matrix save: %v", err)
	}
	secondCleared, err := fx.st.ListForumPermissions(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range secondCleared {
		if row.GroupID == registered.ID {
			t.Fatalf("second still has registered permission after fresh save: %+v", row)
		}
	}
}

func TestGroupForumPermissionsConcurrentCreationPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newGroupAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	registered := fx.groupBySlug(t, "registered")
	category, err := fx.board.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "General", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "First", Slug: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: []int64{first.ID},
		Grants:   map[int64][]forum.Permission{first.ID: {forum.PermissionView, forum.PermissionReply}},
	}); err != nil {
		t.Fatal(err)
	}
	matrix, err := fx.svc.ForumMatrix(ctx, fx.admin, registered.ID)
	if err != nil {
		t.Fatal(err)
	}
	displayed := make([]int64, 0, len(matrix.Forums))
	for _, board := range matrix.Forums {
		displayed = append(displayed, board.ID)
	}

	var wg sync.WaitGroup
	var createErr, matrixErr error
	var created store.Forum
	wg.Add(2)
	go func() {
		defer wg.Done()
		created, createErr = fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{
			CategoryID: category.ID, Title: "Concurrent", Slug: "concurrent", IsPrivate: false,
		})
	}()
	go func() {
		defer wg.Done()
		matrixErr = fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
			ForumIDs: displayed,
			Grants:   map[int64][]forum.Permission{first.ID: {forum.PermissionView}},
		})
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("concurrent forum creation and permission matrix save deadlocked")
	}
	if createErr != nil {
		t.Fatalf("concurrent CreateForum: %v", createErr)
	}
	if matrixErr != nil && !errors.Is(matrixErr, admin.ErrForumMatrixStale) {
		t.Fatalf("concurrent SetForumPermissions error = %v, want nil or ErrForumMatrixStale", matrixErr)
	}
	newPerms, err := fx.st.ListForumPermissions(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	registeredNew := 0
	for _, row := range newPerms {
		if row.GroupID == registered.ID {
			registeredNew++
		}
	}
	if matrixErr == nil {
		if registeredNew != 4 {
			t.Fatalf("new forum default permissions after matrix commit = %+v, want 4", newPerms)
		}
		if perms, err := fx.st.ListForumPermissions(ctx, first.ID); err != nil {
			t.Fatal(err)
		} else {
			for _, row := range perms {
				if row.GroupID == registered.ID && row.Permission == string(forum.PermissionReply) {
					t.Fatalf("matrix save did not replace first forum permissions: %+v", perms)
				}
			}
		}
	} else {
		if registeredNew != 4 {
			t.Fatalf("new forum default permissions after stale matrix = %+v, want 4", newPerms)
		}
	}
}

func TestGroupForumPermissionsConcurrentReorderPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newGroupAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	registered := fx.groupBySlug(t, "registered")
	category, err := fx.board.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "General", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "First", Slug: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "Second", Slug: "second"})
	if err != nil {
		t.Fatal(err)
	}
	third, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{CategoryID: category.ID, Title: "Third", Slug: "third"})
	if err != nil {
		t.Fatal(err)
	}
	allForums := []int64{first.ID, second.ID, third.ID}
	if err := fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
		ForumIDs: allForums,
		Grants: map[int64][]forum.Permission{
			first.ID: {forum.PermissionView, forum.PermissionReply},
		},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		direction := "up"
		if i%2 == 1 {
			direction = "down"
		}
		var wg sync.WaitGroup
		var reorderErr, permsErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			reorderErr = fx.board.MoveForum(ctx, fx.admin, second.ID, direction)
		}()
		go func() {
			defer wg.Done()
			permsErr = fx.svc.SetForumPermissions(ctx, fx.admin, registered.ID, admin.ForumPermissionInput{
				ForumIDs: allForums,
				Grants: map[int64][]forum.Permission{
					first.ID: {forum.PermissionView},
				},
			})
		}()
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("concurrent forum reorder and permission matrix save deadlocked")
		}
		if reorderErr != nil {
			t.Fatalf("MoveForum iteration %d: %v", i, reorderErr)
		}
		if permsErr != nil {
			t.Fatalf("SetForumPermissions iteration %d: %v", i, permsErr)
		}
	}
	rows, err := fx.st.ListForumPermissionsByGroup(ctx, registered.ID)
	if err != nil {
		t.Fatal(err)
	}
	firstView := false
	for _, row := range rows {
		if row.ForumID == first.ID && row.Permission == string(forum.PermissionView) {
			firstView = true
		}
		if row.ForumID == first.ID && row.Permission == string(forum.PermissionReply) {
			t.Fatal("matrix update did not replace first forum permissions")
		}
	}
	if !firstView {
		t.Fatalf("registered permissions after concurrent updates = %+v", rows)
	}
}

type groupHookStore struct {
	store.Store
	onListForums         func(context.Context) error
	onLockForum          func(context.Context, int64) error
	onBeforeLockCategory func(context.Context, int64) error
}

func (s *groupHookStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&groupHookTxStore{Store: tx, parent: s})
	})
}

type groupHookTxStore struct {
	store.Store
	parent *groupHookStore
}

func (s *groupHookTxStore) ListForums(ctx context.Context) ([]store.Forum, error) {
	if s.parent.onListForums != nil {
		if err := s.parent.onListForums(ctx); err != nil {
			return nil, err
		}
	}
	return s.Store.ListForums(ctx)
}

func (s *groupHookTxStore) LockForumByID(ctx context.Context, id int64) (store.Forum, error) {
	board, err := s.Store.LockForumByID(ctx, id)
	if err != nil {
		return store.Forum{}, err
	}
	if s.parent.onLockForum != nil {
		if err := s.parent.onLockForum(ctx, id); err != nil {
			return store.Forum{}, err
		}
	}
	return board, nil
}

func (s *groupHookTxStore) LockCategoryByID(ctx context.Context, id int64) (store.Category, error) {
	if s.parent.onBeforeLockCategory != nil {
		if err := s.parent.onBeforeLockCategory(ctx, id); err != nil {
			return store.Category{}, err
		}
	}
	return s.Store.LockCategoryByID(ctx, id)
}

func TestGroupForumPermissionsConcurrentNewCategoryPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newGroupAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	registered := fx.groupBySlug(t, "registered")
	firstCategory, err := fx.board.CreateCategory(ctx, fx.admin, admin.CategoryInput{Title: "First", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	oldForum, err := fx.board.CreateForum(ctx, fx.admin, admin.ForumInput{
		CategoryID: firstCategory.ID, Title: "Old", Slug: "old",
	})
	if err != nil {
		t.Fatal(err)
	}
	oldDefaults, err := fx.st.ListForumPermissions(ctx, oldForum.ID)
	if err != nil {
		t.Fatal(err)
	}

	moveLocked := make(chan struct{})
	releaseMove := make(chan struct{})
	matrixLockedSecond := make(chan struct{})
	matrixWaitingCategory := make(chan struct{})
	var moveLockOnce, matrixLockOnce, matrixCategoryOnce sync.Once
	var newSecond, newThird store.Forum
	var newCategoryRow store.Category
	var moveErr, matrixErr error
	moveDone := make(chan struct{})

	var triggerOnce sync.Once
	var setupErr error
	matrixStore := &groupHookStore{
		Store: fx.st,
		onBeforeLockCategory: func(ctx context.Context, id int64) error {
			if newCategoryRow.ID != 0 && id == newCategoryRow.ID {
				matrixCategoryOnce.Do(func() { close(matrixWaitingCategory) })
			}
			return nil
		},
		onListForums: func(ctx context.Context) error {
			triggerOnce.Do(func() {
				category, err := fx.st.CreateCategory(ctx, store.Category{Title: "New category", Slug: "new-category", IsVisible: true})
				if err != nil {
					setupErr = err
					return
				}
				newCategoryRow = category
				newSecond, err = fx.st.CreateForum(ctx, store.Forum{
					CategoryID: category.ID, Title: "New second", Slug: "new-second", Position: 0,
				})
				if err != nil {
					setupErr = err
					return
				}
				newThird, err = fx.st.CreateForum(ctx, store.Forum{
					CategoryID: category.ID, Title: "New third", Slug: "new-third", Position: 1,
				})
				if err != nil {
					setupErr = err
					return
				}
				for _, board := range []store.Forum{newSecond, newThird} {
					if err := fx.st.EnsureForumPermission(ctx, board.ID, registered.ID, string(forum.PermissionView)); err != nil {
						setupErr = err
						return
					}
				}
				moveStore := &groupHookStore{
					Store: fx.st,
					onLockForum: func(ctx context.Context, id int64) error {
						if id == newThird.ID {
							moveLockOnce.Do(func() { close(moveLocked) })
							select {
							case <-releaseMove:
							case <-ctx.Done():
								return ctx.Err()
							}
						}
						return nil
					},
				}
				moveBoard := admin.NewBoardService(moveStore)
				go func() {
					defer close(moveDone)
					moveErr = moveBoard.MoveForum(ctx, fx.admin, newThird.ID, "up")
				}()
				select {
				case <-moveLocked:
				case <-ctx.Done():
					setupErr = ctx.Err()
					return
				}
			})
			return setupErr
		},
		onLockForum: func(ctx context.Context, id int64) error {
			if newSecond.ID != 0 && id == newSecond.ID {
				matrixLockOnce.Do(func() { close(matrixLockedSecond) })
			}
			return nil
		},
	}
	matrixSvc := admin.NewGroupService(matrixStore, h.Auth)
	matrixInput := admin.ForumPermissionInput{
		ForumIDs: []int64{oldForum.ID},
		Grants:   map[int64][]forum.Permission{oldForum.ID: {forum.PermissionView}},
	}
	matrixDone := make(chan struct{})
	go func() {
		defer close(matrixDone)
		matrixErr = matrixSvc.SetForumPermissions(ctx, fx.admin, registered.ID, matrixInput)
	}()

	select {
	case <-matrixLockedSecond:
		// An implementation without category coverage reaches forum locks and can
		// deadlock with the in-flight move once the move is released.
	case <-matrixWaitingCategory:
		// The fixed implementation retries and waits on the new category lock.
	case <-ctx.Done():
		t.Fatal("timed out before permission matrix progressed")
	}
	close(releaseMove)
	select {
	case <-moveDone:
	case <-ctx.Done():
		t.Fatal("forum reorder deadlocked with permission matrix save")
	}
	select {
	case <-matrixDone:
	case <-ctx.Done():
		t.Fatal("permission matrix save deadlocked with concurrent category creation/reorder")
	}
	if setupErr != nil {
		t.Fatalf("concurrent category setup: %v", setupErr)
	}
	if moveErr != nil {
		t.Fatalf("MoveForum: %v", moveErr)
	}
	if !errors.Is(matrixErr, admin.ErrForumMatrixStale) {
		t.Fatalf("SetForumPermissions error = %v, want ErrForumMatrixStale", matrixErr)
	}
	oldAfter, err := fx.st.ListForumPermissions(ctx, oldForum.ID)
	if err != nil || len(oldAfter) != len(oldDefaults) {
		t.Fatalf("old forum permissions after stale matrix = %+v, %v, want unchanged %d", oldAfter, err, len(oldDefaults))
	}
	for _, board := range []store.Forum{newSecond, newThird} {
		rows, err := fx.st.ListForumPermissions(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.GroupID == registered.ID && row.Permission == string(forum.PermissionView) {
				found = true
			}
		}
		if !found {
			t.Fatalf("new forum %d lost registered view permission: %+v", board.ID, rows)
		}
	}
}

func TestGroupConcurrentMembershipRemovalsPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := newGroupAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "First", Slug: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fx.svc.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Second", Slug: "second"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, first.ID, fx.memberID); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.AddMember(ctx, fx.admin, second.ID, fx.memberID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs <- fx.svc.RemoveMember(ctx, fx.admin, first.ID, fx.memberID)
	}()
	go func() {
		defer wg.Done()
		errs <- fx.svc.RemoveMember(ctx, fx.admin, second.ID, fx.memberID)
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("concurrent membership removals deadlocked")
	}
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("RemoveMember: %v", err)
		}
	}
	for _, group := range []store.Group{first, second} {
		has, err := fx.st.HasUserGroup(ctx, fx.memberID, group.ID)
		if err != nil || has {
			t.Fatalf("membership in %q after removal = %t, %v", group.Slug, has, err)
		}
	}
}

func installFailAuditTrigger(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	switch h.Config.DatabaseDriver {
	case "sqlite":
		if _, err := h.DB.SQLite.ExecContext(ctx, `
			CREATE TRIGGER fail_audit
			BEFORE INSERT ON audit_log
			BEGIN
				SELECT RAISE(ABORT, 'audit failure injected');
			END`); err != nil {
			t.Fatalf("create sqlite audit trigger: %v", err)
		}
	case "postgres":
		if _, err := h.DB.Postgres.Exec(ctx, `
			CREATE FUNCTION fail_audit_insert() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				RAISE EXCEPTION 'audit failure injected';
			END $$`); err != nil {
			t.Fatalf("create postgres audit function: %v", err)
		}
		if _, err := h.DB.Postgres.Exec(ctx, `
			CREATE TRIGGER fail_audit
			BEFORE INSERT ON audit_log
			FOR EACH ROW EXECUTE FUNCTION fail_audit_insert()`); err != nil {
			t.Fatalf("create postgres audit trigger: %v", err)
		}
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}
}

func installFailRoleUpdateTrigger(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	switch h.Config.DatabaseDriver {
	case "sqlite":
		if _, err := h.DB.SQLite.ExecContext(ctx, `
			CREATE TRIGGER fail_role_update
			BEFORE UPDATE OF role ON users
			BEGIN
				SELECT RAISE(ABORT, 'role update failure injected');
			END`); err != nil {
			t.Fatalf("create sqlite role trigger: %v", err)
		}
	case "postgres":
		if _, err := h.DB.Postgres.Exec(ctx, `
			CREATE FUNCTION fail_role_update() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				RAISE EXCEPTION 'role update failure injected';
			END $$`); err != nil {
			t.Fatalf("create postgres role function: %v", err)
		}
		if _, err := h.DB.Postgres.Exec(ctx, `
			CREATE TRIGGER fail_role_update
			BEFORE UPDATE OF role ON users
			FOR EACH ROW EXECUTE FUNCTION fail_role_update()`); err != nil {
			t.Fatalf("create postgres role trigger: %v", err)
		}
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}
}
