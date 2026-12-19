package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runGroups(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("group_crud_and_permissions", func(t *testing.T) {
		s, userID := factory(t)
		now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
		group, err := s.CreateGroup(ctx, store.Group{
			Name:        "Contributors",
			Slug:        "contributors",
			Description: "Community contributors",
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if group.ID == 0 || group.Name != "Contributors" || group.Slug != "contributors" ||
			group.Description != "Community contributors" || group.IsSystem ||
			!group.CreatedAt.Equal(now) || !group.UpdatedAt.Equal(now) {
			t.Fatalf("CreateGroup = %+v", group)
		}
		if _, err := s.CreateGroup(ctx, store.Group{
			Name: "Contributors",
			Slug: "contributors-two",
		}); err == nil {
			t.Fatal("CreateGroup duplicate name succeeded")
		}
		got, err := s.GetGroupByID(ctx, group.ID)
		if err != nil || got != group {
			t.Fatalf("GetGroupByID = %+v, %v", got, err)
		}
		if _, err := s.GetGroupByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetGroupByID missing error = %v, want ErrNotFound", err)
		}
		locked, err := s.LockGroupByID(ctx, group.ID)
		if err != nil || locked != group {
			t.Fatalf("LockGroupByID = %+v, %v", locked, err)
		}
		if _, err := s.LockGroupByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("LockGroupByID missing error = %v, want ErrNotFound", err)
		}
		updatedAt := now.Add(time.Hour)
		updated, err := s.UpdateGroup(ctx, store.Group{
			ID:          group.ID,
			Name:        "Contributors Updated",
			Slug:        "contributors-updated",
			Description: "Updated",
			UpdatedAt:   updatedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Name != "Contributors Updated" || updated.Slug != "contributors-updated" ||
			updated.Description != "Updated" || updated.IsSystem || !updated.CreatedAt.Equal(now) ||
			!updated.UpdatedAt.Equal(updatedAt) {
			t.Fatalf("UpdateGroup = %+v", updated)
		}
		if _, err := s.UpdateGroup(ctx, store.Group{ID: 999999, Name: "Missing", Slug: "missing"}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateGroup missing error = %v, want ErrNotFound", err)
		}

		for _, permission := range []string{"view_members", "search", "use_pm"} {
			if err := s.EnsureGlobalPermission(ctx, group.ID, permission); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.DeleteGlobalPermissions(ctx, group.ID); err != nil {
			t.Fatal(err)
		}
		permissions, err := s.ListGlobalPermissions(ctx, group.ID)
		if err != nil || len(permissions) != 0 {
			t.Fatalf("ListGlobalPermissions after delete = %v, %v", permissions, err)
		}

		category, err := s.CreateCategory(ctx, store.Category{Title: "General", Slug: "general", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "General", Slug: "general"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureForumPermission(ctx, board.ID, group.ID, "view"); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureForumPermission(ctx, board.ID, group.ID, "reply"); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteForumPermissionsByGroup(ctx, group.ID); err != nil {
			t.Fatal(err)
		}
		rows, err := s.ListForumPermissionsByGroup(ctx, group.ID)
		if err != nil || len(rows) != 0 {
			t.Fatalf("ListForumPermissionsByGroup after delete = %+v, %v", rows, err)
		}

		has, err := s.HasUserGroup(ctx, userID, group.ID)
		if err != nil || has {
			t.Fatalf("HasUserGroup before add = %t, %v", has, err)
		}
		if err := s.EnsureUserGroup(ctx, userID, group.ID); err != nil {
			t.Fatal(err)
		}
		has, err = s.HasUserGroup(ctx, userID, group.ID)
		if err != nil || !has {
			t.Fatalf("HasUserGroup after add = %t, %v", has, err)
		}
		members, err := s.ListGroupMembers(ctx, group.ID)
		if err != nil || len(members) != 1 || members[0].ID != userID {
			t.Fatalf("ListGroupMembers = %+v, %v", members, err)
		}
		account, err := s.GetUserAccountByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if account.ID != userID || account.Username == "" || account.Email == "" || account.Role == "" {
			t.Fatalf("GetUserAccountByID = %+v", account)
		}
		byUsername, err := s.GetUserAccountByIdentifier(ctx, strings.ToUpper(account.Username))
		if err != nil || byUsername.ID != userID {
			t.Fatalf("GetUserAccountByIdentifier username = %+v, %v", byUsername, err)
		}
		byEmail, err := s.GetUserAccountByIdentifier(ctx, strings.ToUpper(account.Email))
		if err != nil || byEmail.ID != userID {
			t.Fatalf("GetUserAccountByIdentifier email = %+v, %v", byEmail, err)
		}
		if _, err := s.GetUserAccountByIdentifier(ctx, "missing-user"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetUserAccountByIdentifier missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.GetUserAccountByID(ctx, "not-a-uuid"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetUserAccountByID invalid error = %v, want ErrNotFound", err)
		}
		if err := s.DeleteUserGroup(ctx, userID, group.ID); err != nil {
			t.Fatal(err)
		}
		has, err = s.HasUserGroup(ctx, userID, group.ID)
		if err != nil || has {
			t.Fatalf("HasUserGroup after delete = %t, %v", has, err)
		}
		if err := s.DeleteUserGroup(ctx, userID, group.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteUserGroup error = %v, want ErrNotFound", err)
		}
		members, err = s.ListGroupMembers(ctx, group.ID)
		if err != nil || len(members) != 0 {
			t.Fatalf("ListGroupMembers after delete = %+v, %v", members, err)
		}

		if err := s.DeleteGroup(ctx, group.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetGroupByID(ctx, group.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetGroupByID deleted error = %v, want ErrNotFound", err)
		}
		if err := s.DeleteGroup(ctx, group.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteGroup error = %v, want ErrNotFound", err)
		}
	})
}
