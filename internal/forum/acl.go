// Package forum implements board reading services and forum authorization.
package forum

import (
	"context"
	"errors"
	"fmt"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// GuestGroupSlug is the built-in group whose forum permissions apply to
// anonymous visitors.
const GuestGroupSlug = "guests"

// GlobalPermission is a site-wide permission stored in global_permissions.
type GlobalPermission string

const (
	GlobalPermissionViewMembers GlobalPermission = "view_members"
	GlobalPermissionSearch      GlobalPermission = "search"
	GlobalPermissionUsePM       GlobalPermission = "use_pm"
)

var orderedGlobalPermissions = []GlobalPermission{
	GlobalPermissionViewMembers,
	GlobalPermissionSearch,
	GlobalPermissionUsePM,
}

// AllGlobalPermissions returns every defined global permission, in canonical
// order. Administrators receive all global permissions as a bypass.
func AllGlobalPermissions() []GlobalPermission {
	return append([]GlobalPermission(nil), orderedGlobalPermissions...)
}

// IsValidGlobalPermission reports whether raw names a defined global
// permission.
func IsValidGlobalPermission(raw string) bool {
	for _, permission := range orderedGlobalPermissions {
		if string(permission) == raw {
			return true
		}
	}
	return false
}

// GlobalPermissionSet is the resolved set of site-wide permissions for a
// viewer.
type GlobalPermissionSet map[GlobalPermission]bool

// Has reports whether permission is in the set.
func (p GlobalPermissionSet) Has(permission GlobalPermission) bool {
	return p[permission]
}

// List returns the granted permissions in canonical order.
func (p GlobalPermissionSet) List() []GlobalPermission {
	granted := make([]GlobalPermission, 0, len(orderedGlobalPermissions))
	for _, permission := range orderedGlobalPermissions {
		if p[permission] {
			granted = append(granted, permission)
		}
	}
	return granted
}

// Permission is a forum-scoped permission stored in forum_permissions.
type Permission string

const (
	PermissionView      Permission = "view"
	PermissionPostTopic Permission = "post_topic"
	PermissionReply     Permission = "reply"
	PermissionAttach    Permission = "attach"
	PermissionModerate  Permission = "moderate"
)

var orderedPermissions = []Permission{
	PermissionView,
	PermissionPostTopic,
	PermissionReply,
	PermissionAttach,
	PermissionModerate,
}

// AllPermissionsList returns every defined forum permission in canonical order.
func AllPermissionsList() []Permission {
	return append([]Permission(nil), orderedPermissions...)
}

// IsValidPermission reports whether raw names a defined forum permission.
func IsValidPermission(raw string) bool {
	for _, permission := range orderedPermissions {
		if string(permission) == raw {
			return true
		}
	}
	return false
}

// AllPermissions returns every defined forum permission. Permissions are
// granted to administrators as a bypass.
func AllPermissions() PermissionSet {
	set := make(PermissionSet, len(orderedPermissions))
	for _, permission := range orderedPermissions {
		set[permission] = true
	}
	return set
}

// PermissionSet is the resolved set of effective forum permissions for a
// viewer on one forum.
type PermissionSet map[Permission]bool

// Has reports whether permission is in the set.
func (p PermissionSet) Has(permission Permission) bool {
	return p[permission]
}

// List returns the granted permissions in canonical order.
func (p PermissionSet) List() []Permission {
	granted := make([]Permission, 0, len(p))
	for _, permission := range orderedPermissions {
		if p[permission] {
			granted = append(granted, permission)
		}
	}
	return granted
}

// ErrForbidden indicates the viewer lacks a required forum permission.
var ErrForbidden = errors.New("forum permission denied")

// Authorizer resolves effective forum permissions for a viewer.
type Authorizer struct {
	store store.Store
}

// NewAuthorizer returns an Authorizer backed by st.
func NewAuthorizer(st store.Store) *Authorizer {
	return &Authorizer{store: st}
}

// viewerGroupIDs returns the groups whose permissions apply to viewer.
// Authenticated viewers use their explicit group memberships. Anonymous
// visitors use the Guests group only.
func (a *Authorizer) viewerGroupIDs(ctx context.Context, viewer *auth.Viewer) ([]int64, error) {
	if viewer.IsAuthenticated() {
		groups, err := a.store.ListUserGroups(ctx, string(viewer.User.ID))
		if err != nil {
			return nil, err
		}
		ids := make([]int64, 0, len(groups))
		for _, group := range groups {
			ids = append(ids, group.ID)
		}
		return ids, nil
	}
	guests, err := a.store.GetGroupBySlug(ctx, GuestGroupSlug)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []int64{guests.ID}, nil
}

// GlobalPermissions resolves the union of global permissions granted to the
// viewer's groups. Anonymous visitors use the Guests group, authenticated
// viewers use their explicit memberships, and administrators receive every
// permission as a bypass.
func (a *Authorizer) GlobalPermissions(ctx context.Context, viewer *auth.Viewer) (GlobalPermissionSet, error) {
	if viewer.IsAdmin() {
		return globalPermissionSet(AllGlobalPermissions()), nil
	}
	groupIDs, err := a.viewerGroupIDs(ctx, viewer)
	if err != nil {
		return nil, err
	}
	permissions := make(GlobalPermissionSet)
	for _, groupID := range groupIDs {
		rows, err := a.store.ListGlobalPermissions(ctx, groupID)
		if err != nil {
			return nil, err
		}
		for _, raw := range rows {
			permission := GlobalPermission(raw)
			if IsValidGlobalPermission(raw) {
				permissions[permission] = true
			}
		}
	}
	return permissions, nil
}

func globalPermissionSet(permissions []GlobalPermission) GlobalPermissionSet {
	set := make(GlobalPermissionSet, len(permissions))
	for _, permission := range permissions {
		set[permission] = true
	}
	return set
}

// CanGlobal reports whether the viewer has a global permission.
func (a *Authorizer) CanGlobal(ctx context.Context, viewer *auth.Viewer, permission GlobalPermission) (bool, error) {
	permissions, err := a.GlobalPermissions(ctx, viewer)
	if err != nil {
		return false, err
	}
	return permissions.Has(permission), nil
}

// RequireGlobal returns ErrForbidden when the viewer lacks a global permission.
func (a *Authorizer) RequireGlobal(ctx context.Context, viewer *auth.Viewer, permission GlobalPermission) error {
	ok, err := a.CanGlobal(ctx, viewer, permission)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: global permission %q required", ErrForbidden, permission)
	}
	return nil
}

// ForumPermissions resolves the union of forum permissions granted to the
// viewer's groups. Administrators bypass forum permissions and receive every
// permission. Forums in hidden categories grant no permissions to non-admins.
func (a *Authorizer) ForumPermissions(ctx context.Context, viewer *auth.Viewer, forumID int64) (PermissionSet, error) {
	if viewer.IsAdmin() {
		return AllPermissions(), nil
	}
	forum, err := a.store.GetForumByID(ctx, forumID)
	if errors.Is(err, store.ErrNotFound) {
		return PermissionSet{}, nil
	}
	if err != nil {
		return nil, err
	}
	return a.forumPermissions(ctx, viewer, forum)
}

func (a *Authorizer) forumPermissions(ctx context.Context, viewer *auth.Viewer, forum store.Forum) (PermissionSet, error) {
	if viewer.IsAdmin() {
		return AllPermissions(), nil
	}
	category, err := a.store.GetCategoryByID(ctx, forum.CategoryID)
	if errors.Is(err, store.ErrNotFound) {
		return PermissionSet{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !CategoryVisible(viewer, category) {
		return PermissionSet{}, nil
	}
	groupIDs, err := a.viewerGroupIDs(ctx, viewer)
	if err != nil {
		return nil, err
	}
	if len(groupIDs) == 0 {
		return PermissionSet{}, nil
	}
	allowed := make(map[int64]struct{}, len(groupIDs))
	for _, groupID := range groupIDs {
		allowed[groupID] = struct{}{}
	}
	rows, err := a.store.ListForumPermissions(ctx, forum.ID)
	if err != nil {
		return nil, err
	}
	permissions := make(PermissionSet)
	for _, row := range rows {
		if _, ok := allowed[row.GroupID]; ok {
			permissions[Permission(row.Permission)] = true
		}
	}
	return permissions, nil
}

// Can reports whether the viewer has permission on forumID.
func (a *Authorizer) Can(ctx context.Context, viewer *auth.Viewer, forumID int64, permission Permission) (bool, error) {
	permissions, err := a.ForumPermissions(ctx, viewer, forumID)
	if err != nil {
		return false, err
	}
	return permissions.Has(permission), nil
}

// Require returns ErrForbidden when the viewer lacks permission on forumID.
func (a *Authorizer) Require(ctx context.Context, viewer *auth.Viewer, forumID int64, permission Permission) error {
	ok, err := a.Can(ctx, viewer, forumID, permission)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: forum %d requires %q", ErrForbidden, forumID, permission)
	}
	return nil
}

// ForumVisibility describes which forums a viewer can view. All is set for
// administrators, who bypass forum permissions.
type ForumVisibility struct {
	All bool
	IDs map[int64]struct{}
}

// Contains reports whether forumID is visible.
func (v ForumVisibility) Contains(forumID int64) bool {
	if v.All {
		return true
	}
	_, ok := v.IDs[forumID]
	return ok
}

// ViewableForums resolves all forums on which the viewer has view permission.
// Forums in hidden categories are excluded for non-admins.
func (a *Authorizer) ViewableForums(ctx context.Context, viewer *auth.Viewer) (ForumVisibility, error) {
	if viewer.IsAdmin() {
		return ForumVisibility{All: true}, nil
	}
	categories, err := a.store.ListCategories(ctx)
	if err != nil {
		return ForumVisibility{}, err
	}
	visibleCategories := make(map[int64]struct{}, len(categories))
	for _, category := range categories {
		if CategoryVisible(viewer, category) {
			visibleCategories[category.ID] = struct{}{}
		}
	}
	forums, err := a.store.ListForums(ctx)
	if err != nil {
		return ForumVisibility{}, err
	}
	forumCategories := make(map[int64]int64, len(forums))
	for _, forum := range forums {
		forumCategories[forum.ID] = forum.CategoryID
	}
	groupIDs, err := a.viewerGroupIDs(ctx, viewer)
	if err != nil {
		return ForumVisibility{}, err
	}
	visibility := ForumVisibility{IDs: make(map[int64]struct{})}
	for _, groupID := range groupIDs {
		rows, err := a.store.ListForumPermissionsByGroup(ctx, groupID)
		if err != nil {
			return ForumVisibility{}, err
		}
		for _, row := range rows {
			if Permission(row.Permission) != PermissionView {
				continue
			}
			categoryID, ok := forumCategories[row.ForumID]
			if !ok {
				continue
			}
			if _, ok := visibleCategories[categoryID]; !ok {
				continue
			}
			visibility.IDs[row.ForumID] = struct{}{}
		}
	}
	return visibility, nil
}
