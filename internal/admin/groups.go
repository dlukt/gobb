package admin

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
)

const (
	// Admin audit action names for group, permission, and role management.
	ActionGroupCreate            = "admin.group.create"
	ActionGroupUpdate            = "admin.group.update"
	ActionGroupDelete            = "admin.group.delete"
	ActionGroupGlobalPermissions = "admin.group.global_permissions"
	ActionGroupForumPermissions  = "admin.group.forum_permissions"
	ActionGroupMemberAdd         = "admin.group.member.add"
	ActionGroupMemberRemove      = "admin.group.member.remove"
	ActionUserRoleUpdate         = "admin.user.role.update"

	maxGroupNameRunes        = 100
	maxGroupDescriptionRunes = 1000
)

var (
	// ErrSystemGroup indicates an operation attempted to delete a system group.
	ErrSystemGroup = errors.New("system group is protected")
	// ErrForumMatrixStale indicates the set of forums changed after the
	// permission matrix page was loaded.
	ErrForumMatrixStale = errors.New("forum permission matrix is stale")

	errGroupForumsChanged = errors.New("forum set changed during permission update")
)

// GroupService manages groups, membership, global permissions, forum
// permissions, and the Administrators group/auth role sync.
type GroupService struct {
	Store store.Store
	Auth  authpkg.ManagementService
}

// NewGroupService returns a group administration service backed by st. authSvc
// is required for membership and role mutations so role and group changes
// commit atomically through the auth service transaction facilities.
func NewGroupService(st store.Store, authSvc authpkg.ManagementService) *GroupService {
	return &GroupService{Store: st, Auth: authSvc}
}

// GroupInput is the editable group form model.
type GroupInput struct {
	Name        string
	Slug        string
	Description string
}

// ForumPermissionMatrix is the administration view of one group's forum
// permission grants for every current forum.
type ForumPermissionMatrix struct {
	Forums  []store.Forum
	Granted map[int64]forum.PermissionSet
}

// ForumPermissionInput replaces one group's forum grants for a displayed set
// of forums. ForumIDs must match the complete current forum set so a stale form
// cannot remove grants for forums created after the page was loaded.
type ForumPermissionInput struct {
	ForumIDs []int64
	Grants   map[int64][]forum.Permission
}

func (s *GroupService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin group service requires a store")
	}
	return nil
}

func (s *GroupService) requireAuth() error {
	if s == nil || s.Auth == nil {
		return errors.New("admin group service requires an auth service")
	}
	return nil
}

func (s *GroupService) runAuthTx(ctx context.Context, fn func(tx store.Store, bound appauth.TxManagement) error) error {
	if err := s.requireAuth(); err != nil {
		return err
	}
	return appauth.InTx(ctx, s.Auth, func(nativeTx any, bound appauth.TxManagement) error {
		txStore, err := bindTxStore(nativeTx)
		if err != nil {
			return err
		}
		return fn(txStore, bound)
	})
}

// ListGroups returns all groups for administration.
func (s *GroupService) ListGroups(ctx context.Context, viewer *appauth.Viewer) ([]store.Group, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	return s.Store.ListGroups(ctx)
}

// GetGroup returns one group for administration.
func (s *GroupService) GetGroup(ctx context.Context, viewer *appauth.Viewer, id int64) (store.Group, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Group{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Group{}, err
	}
	return s.Store.GetGroupByID(ctx, id)
}

func validateGroupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", &ValidationError{Field: "name", Message: "Enter a group name."}
	}
	if !validBoardText(name) || strings.ContainsAny(name, "\r\n\t") {
		return "", &ValidationError{Field: "name", Message: "Group name contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(name) > maxGroupNameRunes {
		return "", &ValidationError{
			Field:   "name",
			Message: fmt.Sprintf("Group name must be at most %d characters.", maxGroupNameRunes),
		}
	}
	return name, nil
}

func validateGroupDescription(raw string) (string, error) {
	description := strings.TrimSpace(raw)
	if !validBoardText(description) {
		return "", &ValidationError{Field: "description", Message: "Description contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(description) > maxGroupDescriptionRunes {
		return "", &ValidationError{
			Field:   "description",
			Message: fmt.Sprintf("Description must be at most %d characters.", maxGroupDescriptionRunes),
		}
	}
	return description, nil
}

func groupNameTaken(groups []store.Group, name string, excludeID int64) bool {
	for _, group := range groups {
		if group.ID != excludeID && strings.EqualFold(group.Name, name) {
			return true
		}
	}
	return false
}

func resolveGroupSlug(ctx context.Context, tx store.Store, rawSlug, name string, excludeID int64) (string, error) {
	slug, explicit, err := parseBoardSlug(rawSlug, name, "group")
	if err != nil {
		return "", err
	}
	check := func(candidate string) (bool, error) {
		existing, err := tx.GetGroupBySlug(ctx, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return existing.ID != excludeID, nil
	}
	if explicit {
		taken, err := check(slug)
		if err != nil {
			return "", err
		}
		if taken {
			return "", &ValidationError{Field: "slug", Message: "A group with this slug already exists."}
		}
		return slug, nil
	}
	for suffix := 1; suffix <= 1000; suffix++ {
		candidate := slugWithSuffix(slug, suffix)
		taken, err := check(candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", errors.New("could not allocate a unique group slug")
}

func groupUniqueViolationField(err error) string {
	if err == nil {
		return ""
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "slug"):
		return "slug"
	case strings.Contains(text, "idx_groups_name"),
		strings.Contains(text, "groups.name"),
		strings.Contains(text, "groups_name"):
		return "name"
	default:
		return ""
	}
}

// CreateGroup validates and inserts a custom group, then records an audit entry
// in the same transaction.
func (s *GroupService) CreateGroup(ctx context.Context, viewer *appauth.Viewer, in GroupInput) (store.Group, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Group{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Group{}, err
	}
	name, err := validateGroupName(in.Name)
	if err != nil {
		return store.Group{}, err
	}
	description, err := validateGroupDescription(in.Description)
	if err != nil {
		return store.Group{}, err
	}
	var created store.Group
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		groups, err := tx.ListGroups(ctx)
		if err != nil {
			return err
		}
		if groupNameTaken(groups, name, 0) {
			return &ValidationError{Field: "name", Message: "A group with this name already exists."}
		}
		slug, err := resolveGroupSlug(ctx, tx, in.Slug, name, 0)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		created, err = tx.CreateGroup(ctx, store.Group{
			Name:        name,
			Slug:        slug,
			Description: description,
			IsSystem:    false,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		if err != nil {
			if isUniqueViolation(err) {
				field := groupUniqueViolationField(err)
				if field == "slug" {
					return &ValidationError{Field: "slug", Message: "A group with this slug already exists."}
				}
				return &ValidationError{Field: "name", Message: "A group with this name already exists."}
			}
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupCreate,
			TargetType: "group",
			TargetID:   strconv.FormatInt(created.ID, 10),
			Metadata: map[string]any{
				"name":        created.Name,
				"slug":        created.Slug,
				"is_system":   created.IsSystem,
				"description": created.Description,
			},
		})
		return err
	})
	if err != nil {
		return store.Group{}, err
	}
	return created, nil
}

// UpdateGroup updates a group's editable fields and audits the change. System
// group slugs are fixed because built-in behavior looks up seeded slugs.
func (s *GroupService) UpdateGroup(ctx context.Context, viewer *appauth.Viewer, id int64, in GroupInput) (store.Group, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Group{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Group{}, err
	}
	name, err := validateGroupName(in.Name)
	if err != nil {
		return store.Group{}, err
	}
	description, err := validateGroupDescription(in.Description)
	if err != nil {
		return store.Group{}, err
	}
	var updated store.Group
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockGroupByID(ctx, id)
		if err != nil {
			return err
		}
		groups, err := tx.ListGroups(ctx)
		if err != nil {
			return err
		}
		if groupNameTaken(groups, name, id) {
			return &ValidationError{Field: "name", Message: "A group with this name already exists."}
		}
		var slug string
		if existing.IsSystem {
			requested := strings.TrimSpace(in.Slug)
			if requested != "" && requested != existing.Slug {
				return &ValidationError{Field: "slug", Message: "System group slugs cannot be changed."}
			}
			slug = existing.Slug
		} else {
			slug, err = resolveGroupSlug(ctx, tx, in.Slug, name, id)
			if err != nil {
				return err
			}
		}
		updated = existing
		updated.Name = name
		updated.Slug = slug
		updated.Description = description
		updated.UpdatedAt = time.Now().UTC()
		updated, err = tx.UpdateGroup(ctx, updated)
		if err != nil {
			if isUniqueViolation(err) {
				field := groupUniqueViolationField(err)
				if field == "slug" {
					return &ValidationError{Field: "slug", Message: "A group with this slug already exists."}
				}
				return &ValidationError{Field: "name", Message: "A group with this name already exists."}
			}
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupUpdate,
			TargetType: "group",
			TargetID:   strconv.FormatInt(updated.ID, 10),
			Metadata: map[string]any{
				"previous_name":        existing.Name,
				"previous_slug":        existing.Slug,
				"previous_description": existing.Description,
				"name":                 updated.Name,
				"slug":                 updated.Slug,
				"description":          updated.Description,
			},
		})
		return err
	})
	if err != nil {
		return store.Group{}, err
	}
	return updated, nil
}

// DeleteGroup removes a custom group (cascading its memberships and permission
// grants) and audits the deletion. System groups cannot be deleted.
func (s *GroupService) DeleteGroup(ctx context.Context, viewer *appauth.Viewer, id int64) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockGroupByID(ctx, id)
		if err != nil {
			return err
		}
		if existing.IsSystem {
			return ErrSystemGroup
		}
		members, err := tx.ListGroupMembers(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.DeleteGroup(ctx, id); err != nil {
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupDelete,
			TargetType: "group",
			TargetID:   strconv.FormatInt(id, 10),
			Metadata: map[string]any{
				"name":         existing.Name,
				"slug":         existing.Slug,
				"member_count": len(members),
			},
		})
		return err
	})
}

func canonicalStoredGlobalPermissions(raw []string) []string {
	set := make(map[forum.GlobalPermission]bool, len(raw))
	for _, value := range raw {
		if forum.IsValidGlobalPermission(value) {
			set[forum.GlobalPermission(value)] = true
		}
	}
	out := make([]string, 0, len(set))
	for _, permission := range forum.AllGlobalPermissions() {
		if set[permission] {
			out = append(out, string(permission))
		}
	}
	return out
}

func normalizeGlobalPermissionInput(raw []string) ([]string, error) {
	set := make(map[forum.GlobalPermission]bool, len(raw))
	for _, value := range raw {
		trimmed := strings.TrimSpace(value)
		if !forum.IsValidGlobalPermission(trimmed) {
			return nil, &ValidationError{Field: "permissions", Message: "Choose only valid global permissions."}
		}
		set[forum.GlobalPermission(trimmed)] = true
	}
	out := make([]string, 0, len(set))
	for _, permission := range forum.AllGlobalPermissions() {
		if set[permission] {
			out = append(out, string(permission))
		}
	}
	return out, nil
}

// ListGlobalPermissions returns one group's global permissions in canonical
// order.
func (s *GroupService) ListGlobalPermissions(ctx context.Context, viewer *appauth.Viewer, groupID int64) ([]string, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	if _, err := s.Store.GetGroupByID(ctx, groupID); err != nil {
		return nil, err
	}
	raw, err := s.Store.ListGlobalPermissions(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return canonicalStoredGlobalPermissions(raw), nil
}

// SetGlobalPermissions replaces a group's global permission set exactly and
// audits the previous and new grants in the same transaction.
func (s *GroupService) SetGlobalPermissions(ctx context.Context, viewer *appauth.Viewer, groupID int64, permissions []string) ([]string, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	normalized, err := normalizeGlobalPermissionInput(permissions)
	if err != nil {
		return nil, err
	}
	var result []string
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.LockGroupByID(ctx, groupID); err != nil {
			return err
		}
		previousRaw, err := tx.ListGlobalPermissions(ctx, groupID)
		if err != nil {
			return err
		}
		previous := canonicalStoredGlobalPermissions(previousRaw)
		if !slicesEqual(previous, normalized) {
			if err := tx.DeleteGlobalPermissions(ctx, groupID); err != nil {
				return err
			}
			for _, permission := range normalized {
				if err := tx.EnsureGlobalPermission(ctx, groupID, permission); err != nil {
					return err
				}
			}
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupGlobalPermissions,
			TargetType: "group",
			TargetID:   strconv.FormatInt(groupID, 10),
			Metadata: map[string]any{
				"previous":    previous,
				"permissions": normalized,
			},
		})
		if err != nil {
			return err
		}
		result = normalized
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ForumMatrix returns every forum together with this group's resolved forum
// permission grants.
func (s *GroupService) ForumMatrix(ctx context.Context, viewer *appauth.Viewer, groupID int64) (ForumPermissionMatrix, error) {
	if err := RequireAdmin(viewer); err != nil {
		return ForumPermissionMatrix{}, err
	}
	if err := s.requireReady(); err != nil {
		return ForumPermissionMatrix{}, err
	}
	if _, err := s.Store.GetGroupByID(ctx, groupID); err != nil {
		return ForumPermissionMatrix{}, err
	}
	forums, err := s.Store.ListForums(ctx)
	if err != nil {
		return ForumPermissionMatrix{}, err
	}
	rows, err := s.Store.ListForumPermissionsByGroup(ctx, groupID)
	if err != nil {
		return ForumPermissionMatrix{}, err
	}
	granted := make(map[int64]forum.PermissionSet)
	for _, row := range rows {
		if !forum.IsValidPermission(row.Permission) {
			continue
		}
		if granted[row.ForumID] == nil {
			granted[row.ForumID] = make(forum.PermissionSet)
		}
		granted[row.ForumID][forum.Permission(row.Permission)] = true
	}
	return ForumPermissionMatrix{Forums: forums, Granted: granted}, nil
}

type forumGrantKey struct {
	forumID    int64
	permission forum.Permission
}

func permissionOrder(permission forum.Permission) int {
	for i, candidate := range forum.AllPermissionsList() {
		if candidate == permission {
			return i
		}
	}
	return len(forum.AllPermissionsList())
}

func formatForumGrants(grants []forumGrantKey) []string {
	out := make([]string, 0, len(grants))
	for _, grant := range grants {
		out = append(out, strconv.FormatInt(grant.forumID, 10)+":"+string(grant.permission))
	}
	return out
}

// SetForumPermissions replaces a group's forum permission grants across the
// displayed forum set exactly and audits the previous and new matrix in the
// same transaction. The displayed forum set must still match all current
// forums; otherwise ErrForumMatrixStale is returned without changing grants.
func (s *GroupService) SetForumPermissions(ctx context.Context, viewer *appauth.Viewer, groupID int64, input ForumPermissionInput) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	expectedForums := make(map[int64]bool, len(input.ForumIDs))
	for _, forumID := range input.ForumIDs {
		if forumID <= 0 {
			return &ValidationError{Field: "permissions", Message: "Choose only existing forums."}
		}
		expectedForums[forumID] = true
	}
	requested := make(map[int64]map[forum.Permission]bool)
	for forumID, permissions := range input.Grants {
		if forumID <= 0 || !expectedForums[forumID] {
			return &ValidationError{Field: "permissions", Message: "Choose only existing forums."}
		}
		for _, permission := range permissions {
			raw := strings.TrimSpace(string(permission))
			if !forum.IsValidPermission(raw) {
				return &ValidationError{Field: "permissions", Message: "Choose only valid forum permissions."}
			}
			if requested[forumID] == nil {
				requested[forumID] = make(map[forum.Permission]bool)
			}
			requested[forumID][forum.Permission(raw)] = true
		}
	}

	var setErr error
	for attempt := 0; attempt < 5; attempt++ {
		setErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			// Lock order: categories -> forums -> group. This matches forum
			// structure administration and seed permission inserts while
			// serializing with other group/permission mutations.
			categories, err := tx.ListCategories(ctx)
			if err != nil {
				return err
			}
			sort.Slice(categories, func(i, j int) bool { return categories[i].ID < categories[j].ID })
			lockedCategories := make(map[int64]bool, len(categories))
			for _, category := range categories {
				if _, err := tx.LockCategoryByID(ctx, category.ID); errors.Is(err, store.ErrNotFound) {
					return errGroupForumsChanged
				} else if err != nil {
					return err
				}
				lockedCategories[category.ID] = true
			}
			forums, err := tx.ListForums(ctx)
			if err != nil {
				return err
			}
			for _, board := range forums {
				// A category created after the initial category list may already
				// contain forums. Retry the whole transaction until every forum's
				// category is locked so ordering matches forum move/update locks.
				if !lockedCategories[board.CategoryID] {
					return errGroupForumsChanged
				}
			}
			sort.Slice(forums, func(i, j int) bool { return forums[i].ID < forums[j].ID })
			for _, board := range forums {
				if _, err := tx.LockForumByID(ctx, board.ID); errors.Is(err, store.ErrNotFound) {
					return errGroupForumsChanged
				} else if err != nil {
					return err
				}
			}
			if _, err := tx.LockGroupByID(ctx, groupID); err != nil {
				return err
			}
			// Re-list after acquiring the group lock: concurrent forum creation
			// whose seeded permissions were waiting on that lock now becomes
			// visible, so a stale matrix is rejected instead of erasing grants.
			forums, err = tx.ListForums(ctx)
			if err != nil {
				return err
			}
			actualForums := make(map[int64]bool, len(forums))
			for _, board := range forums {
				actualForums[board.ID] = true
			}
			if !sameIDSet(expectedForums, actualForums) {
				return ErrForumMatrixStale
			}

			existingRows, err := tx.ListForumPermissionsByGroup(ctx, groupID)
			if err != nil {
				return err
			}
			previousSet := make(map[forumGrantKey]bool)
			for _, row := range existingRows {
				permission := strings.TrimSpace(row.Permission)
				if row.ForumID <= 0 || !forum.IsValidPermission(permission) {
					continue
				}
				previousSet[forumGrantKey{forumID: row.ForumID, permission: forum.Permission(permission)}] = true
			}
			nextSet := make(map[forumGrantKey]bool)
			for forumID, permissions := range requested {
				for permission := range permissions {
					nextSet[forumGrantKey{forumID: forumID, permission: permission}] = true
				}
			}
			keys := make([]forumGrantKey, 0, len(nextSet))
			for key := range nextSet {
				keys = append(keys, key)
			}
			sort.Slice(keys, func(i, j int) bool {
				if keys[i].forumID != keys[j].forumID {
					return keys[i].forumID < keys[j].forumID
				}
				return permissionOrder(keys[i].permission) < permissionOrder(keys[j].permission)
			})
			previousKeys := make([]forumGrantKey, 0, len(previousSet))
			for key := range previousSet {
				previousKeys = append(previousKeys, key)
			}
			sort.Slice(previousKeys, func(i, j int) bool {
				if previousKeys[i].forumID != previousKeys[j].forumID {
					return previousKeys[i].forumID < previousKeys[j].forumID
				}
				return permissionOrder(previousKeys[i].permission) < permissionOrder(previousKeys[j].permission)
			})
			if !grantSetsEqual(previousSet, nextSet) {
				if err := tx.DeleteForumPermissionsByGroup(ctx, groupID); err != nil {
					return err
				}
				for _, key := range keys {
					if err := tx.EnsureForumPermission(ctx, key.forumID, groupID, string(key.permission)); err != nil {
						return err
					}
				}
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionGroupForumPermissions,
				TargetType: "group",
				TargetID:   strconv.FormatInt(groupID, 10),
				Metadata: map[string]any{
					"previous": formatForumGrants(previousKeys),
					"granted":  formatForumGrants(keys),
				},
			})
			return err
		})
		if setErr == nil {
			return nil
		}
		if !errors.Is(setErr, errGroupForumsChanged) {
			return setErr
		}
	}
	return setErr
}

func sameIDSet(a, b map[int64]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for id := range a {
		if !b[id] {
			return false
		}
	}
	return true
}

func grantSetsEqual(a, b map[forumGrantKey]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if !b[key] {
			return false
		}
	}
	return true
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ListGroupMembers returns a group's members ordered by username.
func (s *GroupService) ListGroupMembers(ctx context.Context, viewer *appauth.Viewer, groupID int64) ([]store.UserAccount, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	if _, err := s.Store.GetGroupByID(ctx, groupID); err != nil {
		return nil, err
	}
	return s.Store.ListGroupMembers(ctx, groupID)
}

func resolveUserAccount(ctx context.Context, tx store.Store, raw string) (store.UserAccount, error) {
	identifier := strings.TrimSpace(raw)
	if identifier == "" {
		return store.UserAccount{}, &ValidationError{Field: "user", Message: "Enter a username, email, or user ID."}
	}
	var (
		user store.UserAccount
		err  error
	)
	if _, parseErr := uuid.Parse(identifier); parseErr == nil {
		user, err = tx.GetUserAccountByID(ctx, identifier)
	} else {
		user, err = tx.GetUserAccountByIdentifier(ctx, identifier)
	}
	if errors.Is(err, store.ErrNotFound) {
		return store.UserAccount{}, &ValidationError{Field: "user", Message: "User not found."}
	}
	if err != nil {
		return store.UserAccount{}, err
	}
	return user, nil
}

// AddMember adds a user to a group by username, email, or user ID. Adding a
// user to the Administrators group also promotes the auth role to admin inside
// the same auth transaction. Existing membership is idempotent.
func (s *GroupService) AddMember(ctx context.Context, viewer *appauth.Viewer, groupID int64, identifier string) (store.UserAccount, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.UserAccount{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.UserAccount{}, err
	}
	if err := s.requireAuth(); err != nil {
		return store.UserAccount{}, err
	}
	var result store.UserAccount
	err := s.runAuthTx(ctx, func(tx store.Store, bound appauth.TxManagement) error {
		group, err := tx.LockGroupByID(ctx, groupID)
		if err != nil {
			return err
		}
		user, err := resolveUserAccount(ctx, tx, identifier)
		if err != nil {
			return err
		}
		member, err := tx.HasUserGroup(ctx, user.ID, group.ID)
		if err != nil {
			return err
		}
		isAdminGroup := group.Slug == AdministratorsGroupSlug
		needRoleUpdate := isAdminGroup && user.Role != string(core.RoleAdmin)
		if member && !needRoleUpdate {
			if err := requireAdminState(ctx, tx, viewer); err != nil {
				return err
			}
			result = user
			return nil
		}
		newRole := user.Role
		if isAdminGroup {
			newRole = string(core.RoleAdmin)
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupMemberAdd,
			TargetType: "group",
			TargetID:   strconv.FormatInt(group.ID, 10),
			Metadata: map[string]any{
				"group_slug":     group.Slug,
				"user_id":        user.ID,
				"username":       user.Username,
				"already_member": member,
				"previous_role":  user.Role,
				"role":           newRole,
			},
		}); err != nil {
			return err
		}
		if err := tx.EnsureUserGroup(ctx, user.ID, group.ID); err != nil {
			return fmt.Errorf("add group member: %w", err)
		}
		if needRoleUpdate {
			if _, err := bound.UpdateRole(ctx, core.ID(user.ID), core.RoleAdmin); err != nil {
				return fmt.Errorf("sync admin role: %w", err)
			}
		}
		user.Role = newRole
		result = user
		return nil
	})
	if err != nil {
		return store.UserAccount{}, err
	}
	return result, nil
}

// RemoveMember removes a user from a group. Removing a user from the
// Administrators group also demotes the auth role to user inside the same auth
// transaction.
func (s *GroupService) RemoveMember(ctx context.Context, viewer *appauth.Viewer, groupID int64, userID string) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	if err := s.requireAuth(); err != nil {
		return err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return &ValidationError{Field: "user", Message: "Choose a group member to remove."}
	}
	return s.runAuthTx(ctx, func(tx store.Store, bound appauth.TxManagement) error {
		if err := tx.LockBanGate(ctx); err != nil {
			return err
		}
		group, err := tx.LockGroupByID(ctx, groupID)
		if err != nil {
			return err
		}
		user, err := tx.GetUserAccountByID(ctx, userID)
		if err != nil {
			return err
		}
		member, err := tx.HasUserGroup(ctx, user.ID, group.ID)
		if err != nil {
			return err
		}
		if !member {
			return store.ErrNotFound
		}
		isAdminGroup := group.Slug == AdministratorsGroupSlug
		previousRole := user.Role
		newRole := user.Role
		if isAdminGroup && previousRole == string(core.RoleAdmin) {
			newRole = string(core.RoleUser)
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionGroupMemberRemove,
			TargetType: "group",
			TargetID:   strconv.FormatInt(group.ID, 10),
			Metadata: map[string]any{
				"group_slug":    group.Slug,
				"user_id":       user.ID,
				"username":      user.Username,
				"previous_role": previousRole,
				"role":          newRole,
			},
		}); err != nil {
			return err
		}
		if err := tx.DeleteUserGroup(ctx, user.ID, group.ID); err != nil {
			return fmt.Errorf("remove group member: %w", err)
		}
		if newRole != previousRole {
			if _, err := bound.UpdateRole(ctx, core.ID(user.ID), core.RoleUser); err != nil {
				return fmt.Errorf("sync user role: %w", err)
			}
			return requireUsableAdministrator(ctx, tx, "user")
		}
		return nil
	})
}

// SetUserRole updates a user's auth role and synchronizes Administrators group
// membership in one auth transaction. It is the role->group direction of the
// admin role/group sync and is reused by user administration.
func (s *GroupService) SetUserRole(ctx context.Context, viewer *appauth.Viewer, userID string, role core.Role) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	if err := s.requireAuth(); err != nil {
		return err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return &ValidationError{Field: "user", Message: "Choose a user."}
	}
	if role != core.RoleUser && role != core.RoleAdmin {
		return &ValidationError{Field: "role", Message: "Choose a valid role."}
	}
	return s.runAuthTx(ctx, func(tx store.Store, bound appauth.TxManagement) error {
		if err := tx.LockBanGate(ctx); err != nil {
			return err
		}
		admins, err := tx.GetGroupBySlug(ctx, AdministratorsGroupSlug)
		if err != nil {
			return err
		}
		admins, err = tx.LockGroupByID(ctx, admins.ID)
		if err != nil {
			return err
		}
		user, err := tx.GetUserAccountByID(ctx, userID)
		if err != nil {
			return err
		}
		member, err := tx.HasUserGroup(ctx, user.ID, admins.ID)
		if err != nil {
			return err
		}
		wantMember := role == core.RoleAdmin
		needRole := user.Role != string(role)
		needMembership := member != wantMember
		if !needRole && !needMembership {
			return requireAdminState(ctx, tx, viewer)
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionUserRoleUpdate,
			TargetType: "user",
			TargetID:   user.ID,
			Metadata: map[string]any{
				"user_id":           user.ID,
				"username":          user.Username,
				"previous_role":     user.Role,
				"role":              string(role),
				"was_admin_member":  member,
				"admin_member":      wantMember,
				"administrators_id": admins.ID,
			},
		}); err != nil {
			return err
		}
		if needRole {
			if _, err := bound.UpdateRole(ctx, core.ID(user.ID), role); err != nil {
				return fmt.Errorf("update user role: %w", err)
			}
		}
		if wantMember && !member {
			if err := tx.EnsureUserGroup(ctx, user.ID, admins.ID); err != nil {
				return fmt.Errorf("ensure administrators membership: %w", err)
			}
		}
		if !wantMember && member {
			if err := tx.DeleteUserGroup(ctx, user.ID, admins.ID); err != nil {
				return fmt.Errorf("remove administrators membership: %w", err)
			}
		}
		if !wantMember && needRole {
			return requireUsableAdministrator(ctx, tx, "role")
		}
		return nil
	})
}
