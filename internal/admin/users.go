package admin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// ActionUserUsernameUpdate and ActionUserSessionsRevoke are audit actions
	// for user account administration.
	ActionUserUsernameUpdate = "admin.user.username.update"
	ActionUserSessionsRevoke = "admin.user.sessions.revoke"

	adminUsersPerPage int64 = 50
)

// UserPage is one page of matching accounts and its position in the result set.
type UserPage struct {
	Users      []store.AdminUser
	Total      int64
	Page       int64
	TotalPages int64
	First      int64
	Last       int64
}

// UserDetail is the administration view of an auth user account, profile, and
// group memberships.
type UserDetail struct {
	User      store.AdminUser
	Profile   store.UserProfile
	Groups    []store.Group
	AllGroups []store.Group
}

// UserService manages user accounts, roles, sessions, and group assignments
// for the admin panel.
type UserService struct {
	Store store.Store
	Auth  authpkg.ManagementService
}

// NewUserService returns a user administration service backed by st and
// authSvc. authSvc is required for username, role, session, and group
// mutations so auth-owned state and audit entries commit atomically.
func NewUserService(st store.Store, authSvc authpkg.ManagementService) *UserService {
	return &UserService{Store: st, Auth: authSvc}
}

func (s *UserService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin user service requires a store")
	}
	return nil
}

func (s *UserService) requireAuth() error {
	if s == nil || s.Auth == nil {
		return errors.New("admin user service requires an auth service")
	}
	return nil
}

// ListUsers returns one page of accounts by case-insensitive username or email
// substring. An empty query matches all accounts.
func (s *UserService) ListUsers(ctx context.Context, viewer *appauth.Viewer, query string, page int64) (UserPage, error) {
	if err := RequireAdmin(viewer); err != nil {
		return UserPage{}, err
	}
	if err := s.requireReady(); err != nil {
		return UserPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if page-1 > math.MaxInt64/adminUsersPerPage {
		return UserPage{}, store.ErrNotFound
	}
	offset := (page - 1) * adminUsersPerPage
	users, total, err := s.Store.ListAdminUsersPage(ctx, query, adminUsersPerPage, offset)
	if err != nil {
		return UserPage{}, err
	}
	if page > 1 && offset >= total {
		return UserPage{}, store.ErrNotFound
	}
	result := UserPage{Users: users, Page: page, Total: total}
	if total > 0 {
		result.TotalPages = (total-1)/adminUsersPerPage + 1
		result.First = offset + 1
		result.Last = offset + int64(len(users))
	}
	return result, nil
}

// GetUser returns one account with its forum profile and group assignments.
func (s *UserService) GetUser(ctx context.Context, viewer *appauth.Viewer, userID string) (UserDetail, error) {
	if err := RequireAdmin(viewer); err != nil {
		return UserDetail{}, err
	}
	if err := s.requireReady(); err != nil {
		return UserDetail{}, err
	}
	userID = strings.TrimSpace(userID)
	user, err := s.Store.GetAdminUserByID(ctx, userID)
	if err != nil {
		return UserDetail{}, err
	}
	profile, err := s.Store.GetUserProfile(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		profile = store.UserProfile{UserID: userID}
	} else if err != nil {
		return UserDetail{}, err
	}
	groups, err := s.Store.ListUserGroups(ctx, userID)
	if err != nil {
		return UserDetail{}, err
	}
	allGroups, err := s.Store.ListGroups(ctx)
	if err != nil {
		return UserDetail{}, err
	}
	return UserDetail{User: user, Profile: profile, Groups: groups, AllGroups: allGroups}, nil
}

// UpdateUsername changes an account username through the auth transaction API
// and records an audit entry atomically.
func (s *UserService) UpdateUsername(ctx context.Context, viewer *appauth.Viewer, userID, rawUsername string) (store.AdminUser, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.AdminUser{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.AdminUser{}, err
	}
	if err := s.requireAuth(); err != nil {
		return store.AdminUser{}, err
	}
	username := strings.TrimSpace(rawUsername)
	if username == "" {
		return store.AdminUser{}, &ValidationError{Field: "username", Message: "Enter a username."}
	}
	if err := ValidateUsername(username); err != nil {
		return store.AdminUser{}, &ValidationError{
			Field:   "username",
			Message: "Usernames must be 3–30 characters using letters, numbers, underscores, or hyphens.",
		}
	}
	userID = strings.TrimSpace(userID)
	actorID := string(viewer.User.ID)
	var updated store.AdminUser
	err := runAdminAuthTx(ctx, s.Auth, func(tx store.Store, bound appauth.TxManagement) error {
		// Lock actor and target account rows in a stable order before audit
		// revalidation and update. This serializes concurrent renames, records
		// accurate previous usernames, and prevents reciprocal admin renames
		// from deadlocking on actor FOR SHARE locks.
		lockIDs := []string{actorID, userID}
		sort.Strings(lockIDs)
		seen := make(map[string]bool, len(lockIDs))
		var existing store.AdminUser
		for _, id := range lockIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			locked, err := tx.LockAdminUserByID(ctx, id)
			if errors.Is(err, store.ErrNotFound) && id == actorID {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			if id == userID {
				existing = locked
			}
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionUserUsernameUpdate,
			TargetType: "user",
			TargetID:   existing.ID,
			Metadata: map[string]any{
				"user_id":           existing.ID,
				"previous_username": existing.Username,
				"username":          username,
			},
		}); err != nil {
			return err
		}
		if _, err := bound.UpdateUsername(ctx, core.ID(existing.ID), username); err != nil {
			switch {
			case errors.Is(err, core.ErrUsernameExists):
				return &ValidationError{Field: "username", Message: "That username is already taken."}
			case errors.Is(err, core.ErrInvalidInput):
				return &ValidationError{Field: "username", Message: "Usernames must be 3–30 characters using letters, numbers, underscores, or hyphens."}
			default:
				return fmt.Errorf("update username: %w", err)
			}
		}
		refreshed, err := tx.GetAdminUserByID(ctx, existing.ID)
		if err != nil {
			return err
		}
		updated = refreshed
		return nil
	})
	if err != nil {
		return store.AdminUser{}, err
	}
	return updated, nil
}

// SetRole updates a user's auth role and keeps Administrators group membership
// synchronized in the same auth transaction.
func (s *UserService) SetRole(ctx context.Context, viewer *appauth.Viewer, userID, role string) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	if err := s.requireAuth(); err != nil {
		return err
	}
	return (&GroupService{Store: s.Store, Auth: s.Auth}).SetUserRole(ctx, viewer, userID, core.Role(strings.TrimSpace(role)))
}

// RevokeSessions revokes every active session for the target account and
// records an audit entry in the same auth transaction.
func (s *UserService) RevokeSessions(ctx context.Context, viewer *appauth.Viewer, userID string) error {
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
	return runAdminAuthTx(ctx, s.Auth, func(tx store.Store, bound appauth.TxManagement) error {
		target, err := tx.GetAdminUserByID(ctx, userID)
		if err != nil {
			return err
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionUserSessionsRevoke,
			TargetType: "user",
			TargetID:   target.ID,
			Metadata: map[string]any{
				"user_id":  target.ID,
				"username": target.Username,
				"email":    target.Email,
			},
		}); err != nil {
			return err
		}
		if err := bound.RevokeSessionsByUser(ctx, core.ID(target.ID)); err != nil {
			return fmt.Errorf("revoke user sessions: %w", err)
		}
		return nil
	})
}

// AddGroup adds the target user to a group, preserving Administrators group /
// auth role synchronization through GroupService.
func (s *UserService) AddGroup(ctx context.Context, viewer *appauth.Viewer, userID string, groupID int64) (store.UserAccount, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.UserAccount{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.UserAccount{}, err
	}
	if err := s.requireAuth(); err != nil {
		return store.UserAccount{}, err
	}
	return (&GroupService{Store: s.Store, Auth: s.Auth}).AddMember(ctx, viewer, groupID, strings.TrimSpace(userID))
}

// RemoveGroup removes the target user from a group, preserving Administrators
// group / auth role synchronization through GroupService.
func (s *UserService) RemoveGroup(ctx context.Context, viewer *appauth.Viewer, userID string, groupID int64) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	if err := s.requireAuth(); err != nil {
		return err
	}
	return (&GroupService{Store: s.Store, Auth: s.Auth}).RemoveMember(ctx, viewer, groupID, strings.TrimSpace(userID))
}
