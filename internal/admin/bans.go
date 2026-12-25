package admin

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// Admin audit action names for ban management.
	ActionBanCreate = "admin.ban.create"
	ActionBanRevoke = "admin.ban.revoke"

	maxBanReasonRunes = 1000
)

// BanInput is the editable ban form model. User accepts a username, email, or
// user ID; Email and IP are optional independent identifiers; at least one of
// User, Email, or IP is required.
type BanInput struct {
	User      string
	Email     string
	IP        string
	Reason    string
	ExpiresAt *time.Time
}

// BanService manages user, email, and IP bans for the admin panel.
type BanService struct {
	Store store.Store
	Auth  authpkg.ManagementService
}

// NewBanService returns a ban administration service backed by st and
// authSvc. authSvc is required so creating a ban can revoke matching user
// sessions in the same auth transaction.
func NewBanService(st store.Store, authSvc authpkg.ManagementService) *BanService {
	return &BanService{Store: st, Auth: authSvc}
}

func (s *BanService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin ban service requires a store")
	}
	return nil
}

func (s *BanService) requireAuth() error {
	if s == nil || s.Auth == nil {
		return errors.New("admin ban service requires an auth service")
	}
	return nil
}

// ListBans returns all ban records newest first.
func (s *BanService) ListBans(ctx context.Context, viewer *appauth.Viewer) ([]store.Ban, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	return s.Store.ListBans(ctx)
}

func validateBanReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if !validBoardText(reason) {
		return "", &ValidationError{Field: "reason", Message: "Reason contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(reason) > maxBanReasonRunes {
		return "", &ValidationError{
			Field:   "reason",
			Message: fmt.Sprintf("Reason must be at most %d characters.", maxBanReasonRunes),
		}
	}
	return reason, nil
}

func normalizeBanIP(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil || addr.Zone() != "" {
		return "", false
	}
	return addr.Unmap().String(), true
}

// CreateBan validates and inserts a ban, resolves target accounts, revokes
// their sessions via the auth transaction API, and records an audit entry.
func (s *BanService) CreateBan(ctx context.Context, viewer *appauth.Viewer, in BanInput) (store.Ban, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Ban{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Ban{}, err
	}
	if err := s.requireAuth(); err != nil {
		return store.Ban{}, err
	}
	userRaw := strings.TrimSpace(in.User)
	emailRaw := strings.ToLower(strings.TrimSpace(in.Email))
	ipRaw := strings.TrimSpace(in.IP)
	reason, err := validateBanReason(in.Reason)
	if err != nil {
		return store.Ban{}, err
	}
	var ip *string
	if ipRaw != "" {
		normalized, ok := normalizeBanIP(ipRaw)
		if !ok {
			return store.Ban{}, &ValidationError{Field: "ip", Message: "Enter a valid IP address."}
		}
		ip = &normalized
	}
	if emailRaw != "" {
		if err := ValidateEmail(emailRaw); err != nil {
			return store.Ban{}, &ValidationError{Field: "email", Message: "Enter a valid email address."}
		}
	}
	if userRaw == "" && emailRaw == "" && ip == nil {
		return store.Ban{}, &ValidationError{Field: "target", Message: "Enter a user, email address, or IP address to ban."}
	}
	var expires *time.Time
	if in.ExpiresAt != nil {
		t := in.ExpiresAt.UTC()
		if !t.After(time.Now().UTC()) {
			return store.Ban{}, &ValidationError{Field: "expires_at", Message: "Expiry must be in the future."}
		}
		expires = &t
	}
	var created store.Ban
	err = runAdminAuthTx(ctx, s.Auth, func(tx store.Store, bound appauth.TxManagement) error {
		if err := tx.LockBanGate(ctx); err != nil {
			return err
		}
		var targetUser *store.UserAccount
		if userRaw != "" {
			account, err := resolveUserAccount(ctx, tx, userRaw)
			if err != nil {
				return err
			}
			targetUser = &account
		}
		var emailUser *store.UserAccount
		if emailRaw != "" {
			account, err := tx.GetUserAccountByIdentifier(ctx, emailRaw)
			switch {
			case err == nil:
				emailUser = &account
			case errors.Is(err, store.ErrNotFound):
			default:
				return err
			}
		}
		ban := store.Ban{
			Reason:    reason,
			ExpiresAt: expires,
			CreatedBy: string(viewer.User.ID),
			CreatedAt: time.Now().UTC(),
		}
		if targetUser != nil {
			id := targetUser.ID
			ban.UserID = &id
		}
		if emailRaw != "" {
			email := emailRaw
			ban.Email = &email
		}
		if ip != nil {
			value := *ip
			ban.IP = &value
		}
		created, err = tx.CreateBan(ctx, ban)
		if err != nil {
			return err
		}
		metadata := map[string]any{"reason": created.Reason}
		if targetUser != nil {
			metadata["user_id"] = targetUser.ID
			metadata["username"] = targetUser.Username
		}
		if emailRaw != "" {
			metadata["email"] = emailRaw
		}
		if ip != nil {
			metadata["ip"] = *ip
		}
		if expires != nil {
			metadata["expires_at"] = expires.Format(time.RFC3339)
		}
		if _, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionBanCreate,
			TargetType: "ban",
			TargetID:   strconv.FormatInt(created.ID, 10),
			Metadata:   metadata,
		}); err != nil {
			return err
		}
		if created.UserID != nil || created.Email != nil {
			if err := requireUsableAdministrator(ctx, tx, "target"); err != nil {
				return err
			}
		}
		targets := make([]string, 0, 2)
		seen := make(map[string]bool, 2)
		if targetUser != nil {
			seen[targetUser.ID] = true
			targets = append(targets, targetUser.ID)
		}
		if emailUser != nil && !seen[emailUser.ID] {
			seen[emailUser.ID] = true
			targets = append(targets, emailUser.ID)
		}
		sort.Strings(targets)
		for _, id := range targets {
			if err := bound.RevokeSessionsByUser(ctx, core.ID(id)); err != nil {
				return fmt.Errorf("revoke banned user sessions: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return store.Ban{}, err
	}
	return created, nil
}

// RevokeBan marks a ban revoked and records an audit entry atomically.
func (s *BanService) RevokeBan(ctx context.Context, viewer *appauth.Viewer, id int64) (store.Ban, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Ban{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Ban{}, err
	}
	var updated store.Ban
	err := s.Store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.LockBanGate(ctx); err != nil {
			return err
		}
		existing, err := tx.GetBanByID(ctx, id)
		if err != nil {
			return err
		}
		if existing.RevokedAt != nil {
			return store.ErrNotFound
		}
		updated, err = tx.RevokeBan(ctx, id, string(viewer.User.ID), time.Now().UTC())
		if err != nil {
			return err
		}
		metadata := map[string]any{"reason": existing.Reason}
		if existing.UserID != nil {
			metadata["user_id"] = *existing.UserID
		}
		if existing.Email != nil {
			metadata["email"] = *existing.Email
		}
		if existing.IP != nil {
			metadata["ip"] = *existing.IP
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionBanRevoke,
			TargetType: "ban",
			TargetID:   strconv.FormatInt(id, 10),
			Metadata:   metadata,
		})
		return err
	})
	if err != nil {
		return store.Ban{}, err
	}
	return updated, nil
}
