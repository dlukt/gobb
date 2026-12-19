package auth

import (
	"context"

	"github.com/deicod/auth/core"
)

// Viewer is the authenticated user for a request, or an anonymous guest when
// User is nil.
type Viewer struct {
	User    *core.UserPublic
	Session *core.SessionPublic
	// ClientIP is the request's resolved client address, used for IP ban checks
	// inside service transactions.
	ClientIP string
	// requireEmailVerification records the active site policy for write gating.
	requireEmailVerification bool
}

// IsAuthenticated reports whether the viewer has a valid session.
func (v *Viewer) IsAuthenticated() bool {
	return v != nil && v.User != nil
}

// IsAdmin reports whether the viewer has the auth administrator role.
func (v *Viewer) IsAdmin() bool {
	return v != nil && v.User != nil && v.User.Role == core.RoleAdmin
}

// IsVerified reports whether the viewer's email address is verified.
func (v *Viewer) IsVerified() bool {
	return v != nil && v.User != nil && v.User.IsVerified
}

// CanWrite reports whether the viewer may create content or upload media.
// Guests never can; unverified accounts are blocked only while the site's
// require-email-verification policy is enabled.
func (v *Viewer) CanWrite() bool {
	if v == nil || v.User == nil {
		return false
	}
	return v.User.IsVerified || !v.requireEmailVerification
}

// RequireEmailVerification reports whether the active policy requires verified
// email for writes.
func (v *Viewer) RequireEmailVerification() bool {
	return v != nil && v.requireEmailVerification
}

type viewerContextKey struct{}
type csrfContextKey struct{}

// WithViewer stores the request viewer in ctx.
func WithViewer(ctx context.Context, viewer *Viewer) context.Context {
	if viewer == nil {
		viewer = &Viewer{}
	}
	return context.WithValue(ctx, viewerContextKey{}, viewer)
}

// ViewerFromContext returns the request viewer, or an anonymous guest viewer
// when none has been installed.
func ViewerFromContext(ctx context.Context) *Viewer {
	if viewer, ok := ctx.Value(viewerContextKey{}).(*Viewer); ok && viewer != nil {
		return viewer
	}
	return &Viewer{}
}

// WithCSRFToken stores the request's signed CSRF token in ctx for form
// rendering.
func WithCSRFToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, csrfContextKey{}, token)
}

// CSRFToken returns the request's signed CSRF token for hidden form fields.
func CSRFToken(ctx context.Context) string {
	token, _ := ctx.Value(csrfContextKey{}).(string)
	return token
}
