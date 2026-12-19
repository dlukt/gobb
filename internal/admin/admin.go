// Package admin provisions gobb administrators through the auth service and the
// forum store.
package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"

	authpkg "github.com/deicod/auth"
	authconfig "github.com/deicod/auth/config"
	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// AdministratorsGroupSlug is the seeded system group for administrators.
	AdministratorsGroupSlug = "administrators"
	// ActionCreateAdmin is the audit action recorded by the create-admin flow.
	ActionCreateAdmin = "admin.create"

	maxPasswordLength = 1024
	maxUsernameLength = 30
	minUsernameLength = 3
)

// Input describes the administrator account to create.
type Input struct {
	Username string
	Email    string
	Password string
}

// Result reports the created administrator and its related records.
type Result struct {
	User  core.UserPublic
	Group store.Group
	Audit store.AuditEntry
}

// Mailer captures the verification token issued during registration without
// sending email. It implements the auth package's email.Sender contract and is
// safe for concurrent use.
type Mailer struct {
	mu                sync.Mutex
	verificationToken string
}

// SendVerification captures the verification token for the admin flow.
func (m *Mailer) SendVerification(_ context.Context, _ core.User, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verificationToken = token
	return nil
}

// SendPasswordReset intentionally discards the message.
func (m *Mailer) SendPasswordReset(context.Context, core.User, string) error { return nil }

// SendEmailChange intentionally discards the message.
func (m *Mailer) SendEmailChange(context.Context, core.User, string, string) error { return nil }

// SendEmailChangeAlert intentionally discards the message.
func (m *Mailer) SendEmailChangeAlert(context.Context, core.User, string) error { return nil }

// resetVerificationToken clears any token captured by an earlier call.
func (m *Mailer) resetVerificationToken() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verificationToken = ""
}

// VerificationToken returns the most recently captured verification token.
func (m *Mailer) VerificationToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.verificationToken
}

// Creator provisions administrators using a ManagementService opened with a
// capturing *Mailer. Forum tables are updated on the auth service's native
// transaction so role, membership, and audit changes commit atomically.
type Creator struct {
	Auth   authpkg.ManagementService
	Mailer *Mailer
}

// ValidateUsername mirrors deicod/auth's registration username trimming and
// character rules.
func ValidateUsername(username string) error {
	username = strings.TrimSpace(username)
	if len(username) < minUsernameLength || len(username) > maxUsernameLength {
		return fmt.Errorf("%w: invalid username (must be 3-30 chars, alphanumeric, underscore, or hyphen)", core.ErrInvalidInput)
	}
	for i := 0; i < len(username); i++ {
		c := username[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return fmt.Errorf("%w: invalid username (must be 3-30 chars, alphanumeric, underscore, or hyphen)", core.ErrInvalidInput)
		}
	}
	return nil
}

// ValidateEmail mirrors deicod/auth's registration normalization and address
// checks.
func ValidateEmail(raw string) error {
	if len(raw) > core.MaxEmailLength {
		return fmt.Errorf("%w: email too long", core.ErrInvalidInput)
	}
	email := strings.ToLower(strings.TrimSpace(raw))
	if !strings.Contains(email, "@") {
		return fmt.Errorf("%w: invalid email format", core.ErrInvalidInput)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return fmt.Errorf("%w: invalid email format", core.ErrInvalidInput)
	}
	return nil
}

// ValidatePassword applies the auth package's default registration password
// policy.
func ValidatePassword(password string) error {
	if len(password) > maxPasswordLength {
		return fmt.Errorf("%w: password too long", core.ErrInvalidInput)
	}
	cfg := authconfig.DefaultPassword()
	if !cfg.Validation {
		return nil
	}
	if len(password) < cfg.MinLength {
		return fmt.Errorf("%w: password must be at least %d characters", core.ErrInvalidInput, cfg.MinLength)
	}
	if !cfg.RequireUppercase && !cfg.RequireLowercase && !cfg.RequireNumber && !cfg.RequireSpecial {
		return nil
	}
	var hasUpper, hasLower, hasNumber, hasSpecial bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasNumber = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSpecial = true
		}
	}
	if cfg.RequireUppercase && !hasUpper {
		return fmt.Errorf("%w: password must contain at least one uppercase letter", core.ErrInvalidInput)
	}
	if cfg.RequireLowercase && !hasLower {
		return fmt.Errorf("%w: password must contain at least one lowercase letter", core.ErrInvalidInput)
	}
	if cfg.RequireNumber && !hasNumber {
		return fmt.Errorf("%w: password must contain at least one number", core.ErrInvalidInput)
	}
	if cfg.RequireSpecial && !hasSpecial {
		return fmt.Errorf("%w: password must contain at least one special character", core.ErrInvalidInput)
	}
	return nil
}

// ValidateInput checks all create-admin fields against registration rules.
func ValidateInput(in Input) error {
	if err := ValidateUsername(in.Username); err != nil {
		return err
	}
	if err := ValidateEmail(in.Email); err != nil {
		return err
	}
	return ValidatePassword(in.Password)
}

// Create registers a verified administrator, promotes the auth role, ensures
// Administrators group membership, and records an audit entry. Role promotion,
// group membership, audit insertion, and session revocation share one
// auth-bound database transaction. Duplicate email or username errors preserve
// the auth package sentinel errors. Any later failure removes the newly
// provisioned account so a transient failure can be retried.
func (c *Creator) Create(ctx context.Context, in Input) (result Result, retErr error) {
	if c == nil || c.Auth == nil || c.Mailer == nil {
		return Result{}, errors.New("admin creator requires auth service and mailer")
	}
	if err := ValidateInput(in); err != nil {
		return Result{}, err
	}
	username := strings.TrimSpace(in.Username)
	email := strings.ToLower(strings.TrimSpace(in.Email))

	c.Mailer.resetVerificationToken()
	registered, err := c.Auth.Register(ctx, core.RegisterCommand{
		Email:     email,
		Username:  username,
		Password:  in.Password,
		UserAgent: "gobb create-admin",
	})
	if err != nil {
		switch {
		case errors.Is(err, core.ErrEmailExists):
			return Result{}, fmt.Errorf("email %q is already registered: %w", email, core.ErrEmailExists)
		case errors.Is(err, core.ErrUsernameExists):
			return Result{}, fmt.Errorf("username %q is already registered: %w", username, core.ErrUsernameExists)
		default:
			return Result{}, fmt.Errorf("register admin: %w", err)
		}
	}
	succeeded := false
	defer func() {
		if succeeded {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := c.deleteProvisionedUser(cleanupCtx, registered.User.ID); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("clean up failed admin account: %w", err))
		}
	}()

	token := c.Mailer.VerificationToken()
	if token == "" {
		return Result{}, errors.New("register admin: verification token was not captured")
	}
	verified, err := c.Auth.VerifyEmail(ctx, core.VerifyEmailCommand{Token: token})
	if err != nil {
		return Result{}, fmt.Errorf("verify admin email: %w", err)
	}

	var (
		promoted core.UserPublic
		group    store.Group
		audit    store.AuditEntry
	)
	err = auth.InTx(ctx, c.Auth, func(nativeTx any, bound auth.TxManagement) error {
		txStore, err := bindTxStore(nativeTx)
		if err != nil {
			return err
		}
		group, err = txStore.GetGroupBySlug(ctx, AdministratorsGroupSlug)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("administrators group not found (run migrations and seeding first): %w", err)
			}
			return fmt.Errorf("load administrators group: %w", err)
		}
		// Lock order: group -> user, matching group membership and role
		// administration transactions.
		group, err = txStore.LockGroupByID(ctx, group.ID)
		if err != nil {
			return fmt.Errorf("lock administrators group: %w", err)
		}
		promoted, err = bound.UpdateRole(ctx, verified.User.ID, core.RoleAdmin)
		if err != nil {
			return fmt.Errorf("promote admin role: %w", err)
		}
		if err := txStore.EnsureUserGroup(ctx, string(promoted.ID), group.ID); err != nil {
			return fmt.Errorf("ensure administrators membership: %w", err)
		}
		metadata, err := json.Marshal(map[string]string{
			"email":    promoted.Email,
			"username": promoted.Username,
		})
		if err != nil {
			return fmt.Errorf("encode admin audit metadata: %w", err)
		}
		audit, err = txStore.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: string(promoted.ID),
			Action:      ActionCreateAdmin,
			TargetType:  "user",
			TargetID:    string(promoted.ID),
			Metadata:    string(metadata),
			CreatedAt:   time.Now().UTC(),
		})
		if err != nil {
			return fmt.Errorf("record admin audit entry: %w", err)
		}
		// The CLI does not use the session created by Register.
		if err := bound.RevokeSessionsByUser(ctx, promoted.ID); err != nil {
			return fmt.Errorf("revoke create-admin session: %w", err)
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	succeeded = true
	return Result{User: promoted, Group: group, Audit: audit}, nil
}

func bindTxStore(tx any) (store.Store, error) {
	switch t := tx.(type) {
	case *sql.Tx:
		return sqlitestore.NewTx(t), nil
	case pgx.Tx:
		return postgresstore.NewTx(t), nil
	default:
		return nil, fmt.Errorf("unsupported auth transaction type %T", tx)
	}
}

func (c *Creator) deleteProvisionedUser(ctx context.Context, userID core.ID) error {
	return auth.InTx(ctx, c.Auth, func(tx any, _ auth.TxManagement) error {
		switch t := tx.(type) {
		case *sql.Tx:
			_, err := t.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, string(userID))
			return err
		case pgx.Tx:
			id, err := uuid.Parse(string(userID))
			if err != nil {
				return err
			}
			_, err = t.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
			return err
		default:
			return fmt.Errorf("unsupported auth transaction type %T", tx)
		}
	})
}
