package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// ErrForbidden indicates that the viewer lacks the administrator auth role.
var ErrForbidden = errors.New("administrator access required")

// RequireAdmin verifies that viewer is signed in with the auth administrator
// role. Group membership is not consulted here; the admin role is the
// authoritative gate for the administration panel.
func RequireAdmin(viewer *auth.Viewer) error {
	if viewer == nil || !viewer.IsAuthenticated() || !viewer.IsAdmin() {
		return ErrForbidden
	}
	return nil
}

// AuditAction describes an administrator action to record in audit_log. Metadata
// is serialized as a JSON object.
type AuditAction struct {
	Action     string
	TargetType string
	TargetID   string
	ForumID    *int64
	Metadata   map[string]any
}

func runAdminAuthTx(ctx context.Context, authSvc authpkg.ManagementService, fn func(tx store.Store, bound auth.TxManagement) error) error {
	if authSvc == nil {
		return errors.New("admin service requires an auth service")
	}
	return auth.InTx(ctx, authSvc, func(nativeTx any, bound auth.TxManagement) error {
		txStore, err := bindTxStore(nativeTx)
		if err != nil {
			return err
		}
		return fn(txStore, bound)
	})
}

func requireAdminState(ctx context.Context, st store.Store, viewer *auth.Viewer) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if st == nil {
		return errors.New("store is required")
	}
	// Revalidate the auth role from the store so a demoted administrator cannot
	// be recorded as an actor through a stale viewer or request claim.
	state, err := st.GetUserAuthState(ctx, string(viewer.User.ID))
	if errors.Is(err, store.ErrNotFound) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("revalidate admin actor: %w", err)
	}
	if state.Role != string(core.RoleAdmin) {
		return ErrForbidden
	}
	return nil
}

// requireUsableAdministrator checks the pending changes while the transaction
// holds the ban gate. A validation error rolls back the entire change.
func requireUsableAdministrator(ctx context.Context, tx store.Store, field string) error {
	usable, err := tx.HasUsableAdministrator(ctx, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("check for usable administrator: %w", err)
	}
	if !usable {
		return &ValidationError{Field: field, Message: "This change would leave the board without a usable administrator. Promote another account or lift an existing administrator ban first."}
	}
	return nil
}

// RecordAudit validates an administrator viewer, revalidates the admin role
// from the store, and writes one audit entry. Pass the transaction-bound store
// when calling inside a mutation transaction so role validation, the audit
// record, and the action commit or roll back atomically.
func RecordAudit(ctx context.Context, st store.Store, viewer *auth.Viewer, action AuditAction) (store.AuditEntry, error) {
	if err := requireAdminState(ctx, st, viewer); err != nil {
		return store.AuditEntry{}, err
	}
	actionName := strings.TrimSpace(action.Action)
	if actionName == "" {
		return store.AuditEntry{}, errors.New("audit action is required")
	}
	targetType := strings.TrimSpace(action.TargetType)
	if targetType == "" {
		return store.AuditEntry{}, errors.New("audit target type is required")
	}
	metadata := "{}"
	if len(action.Metadata) > 0 {
		encoded, err := json.Marshal(action.Metadata)
		if err != nil {
			return store.AuditEntry{}, fmt.Errorf("encode admin audit metadata: %w", err)
		}
		metadata = string(encoded)
	}
	entry, err := st.InsertAudit(ctx, store.AuditEntry{
		ActorUserID: string(viewer.User.ID),
		Action:      actionName,
		TargetType:  targetType,
		TargetID:    strings.TrimSpace(action.TargetID),
		ForumID:     action.ForumID,
		Metadata:    metadata,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		return store.AuditEntry{}, fmt.Errorf("record admin audit entry: %w", err)
	}
	return entry, nil
}
