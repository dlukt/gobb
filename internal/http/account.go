package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/clientip"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const (
	accountPageCacheControl = "private, no-store"
	registeredGroupSlug     = "registered"
)

// RateLimiter is the hook used by sensitive account handlers. Implementations
// decide whether key may perform another action within window, allowing at
// most limit actions. A nil hook in Config allows every request.
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

func (h *handler) registerAccountRoutes() {
	h.mux.HandleFunc("GET /register", h.registerForm)
	h.mux.HandleFunc("POST /register", h.registerSubmit)
	h.mux.HandleFunc("GET /login", h.loginForm)
	h.mux.HandleFunc("POST /login", h.loginSubmit)
	h.mux.HandleFunc("POST /logout", h.logout)
	h.mux.HandleFunc("GET /verify-email", h.verifyEmailForm)
	h.mux.HandleFunc("POST /verify-email", h.verifyEmailSubmit)
	h.mux.HandleFunc("GET /resend-verification", h.resendVerificationForm)
	h.mux.HandleFunc("POST /resend-verification", h.resendVerificationSubmit)
	h.mux.HandleFunc("GET /forgot-password", h.forgotPasswordForm)
	h.mux.HandleFunc("POST /forgot-password", h.forgotPasswordSubmit)
	h.mux.HandleFunc("GET /reset-password", h.resetPasswordForm)
	h.mux.HandleFunc("POST /reset-password", h.resetPasswordSubmit)
	h.mux.HandleFunc("GET /settings/account", h.settingsAccount)
	h.mux.HandleFunc("POST /settings/account", h.settingsAccount)
	h.mux.HandleFunc("GET /settings/password", h.settingsPassword)
	h.mux.HandleFunc("POST /settings/password", h.settingsPassword)
	h.mux.HandleFunc("POST /settings/sessions/revoke-all", h.revokeAllSessions)
}

func (h *handler) authService(w http.ResponseWriter, r *http.Request) (authpkg.ManagementService, bool) {
	if h.auth == nil || h.auth.Management() == nil {
		h.logger.Error("auth service is not configured", "method", r.Method, "path", r.URL.Path)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return nil, false
	}
	return h.auth.Management(), true
}

func (h *handler) renderAccountPage(w http.ResponseWriter, r *http.Request, status int, section, canonical string, build func(layouts.Page) templ.Component) {
	w.Header().Set("Cache-Control", accountPageCacheControl)
	h.renderPage(w, r, status, section, "", canonical, build)
}

func (h *handler) renderAccountInternalError(w http.ResponseWriter, r *http.Request, action string, err error) {
	h.logger.Error("account action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
}

func (h *handler) redirectWithFlash(w http.ResponseWriter, r *http.Request, location, kind, message string) {
	if message != "" {
		if err := h.setFlash(w, layouts.Flash{Kind: kind, Message: message}); err != nil {
			h.logger.Error("set flash failed", "method", r.Method, "path", r.URL.Path, "error", err)
		}
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (h *handler) clientIP(r *http.Request) string {
	if ip := clientip.Resolve(r, h.trustedProxies); ip != "" {
		return ip
	}
	return "unknown"
}

func (h *handler) rateLimitSubject(r *http.Request) string {
	if viewer := appauth.ViewerFromContext(r.Context()); viewer.IsAuthenticated() {
		return "user:" + string(viewer.User.ID)
	}
	return "ip:" + h.clientIP(r)
}

func (h *handler) checkRateLimit(w http.ResponseWriter, r *http.Request, action, settingKey string, fallback int, window time.Duration) bool {
	if h.rateLimiter == nil {
		return true
	}
	limit, err := h.positiveIntSetting(r.Context(), settingKey, int64(fallback))
	if err != nil {
		h.renderAccountInternalError(w, r, action, err)
		return false
	}
	allowed, err := h.rateLimiter.Allow(r.Context(), action+":"+h.rateLimitSubject(r), int(limit), window)
	if err != nil {
		h.renderAccountInternalError(w, r, action, err)
		return false
	}
	if !allowed {
		w.Header().Set("Retry-After", strconv.FormatInt(int64(window/time.Second), 10))
		h.renderStatus(w, r, http.StatusTooManyRequests, "Too many requests", "Please wait before trying again.")
		return false
	}
	return true
}

func (h *handler) boolSetting(ctx context.Context, key string, fallback bool) (bool, error) {
	if h.store == nil {
		return fallback, nil
	}
	raw, err := h.store.GetSetting(ctx, key)
	switch {
	case err == nil:
		value, parseErr := strconv.ParseBool(strings.TrimSpace(raw))
		if parseErr != nil {
			return false, fmt.Errorf("invalid %s setting: %w", key, parseErr)
		}
		return value, nil
	case errors.Is(err, store.ErrNotFound):
		return fallback, nil
	default:
		return false, err
	}
}

func (h *handler) ensureAccountDefaults(ctx context.Context, userID string) {
	if h.store == nil || userID == "" {
		return
	}
	err := h.store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.EnsureUserProfile(ctx, userID); err != nil {
			return err
		}
		if _, err := tx.EnsureUserSettings(ctx, userID); err != nil {
			return err
		}
		// Only initialize the Registered group once. Later logins repair
		// missing profile/settings rows but preserve administrator removal of
		// explicit group membership.
		initialized, err := tx.UserDefaultsInitialized(ctx, userID)
		if err != nil {
			return err
		}
		if initialized {
			return nil
		}
		group, err := tx.GetGroupBySlug(ctx, registeredGroupSlug)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return err
		}
		if err := tx.EnsureUserGroup(ctx, userID, group.ID); err != nil {
			return err
		}
		return tx.MarkUserDefaultsInitialized(ctx, userID)
	})
	if err != nil {
		h.logger.Warn("ensure account defaults failed", "user_id", userID, "error", err)
	}
}

func safeNext(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\\r\n\x00") {
		return ""
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") {
		return ""
	}
	return raw
}

func isTokenError(err error) bool {
	return errors.Is(err, core.ErrTokenNotFound) || errors.Is(err, core.ErrTokenExpired) || errors.Is(err, core.ErrTokenConsumed)
}

func safeFormEmail(email string) string {
	if len(email) > core.MaxEmailLength {
		return ""
	}
	return email
}

func (h *handler) registerForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	if appauth.ViewerFromContext(r.Context()).IsAuthenticated() {
		h.redirectWithFlash(w, r, "/", "info", "You are already signed in.")
		return
	}
	enabled, err := h.boolSetting(r.Context(), "registration.enabled", true)
	if err != nil {
		h.renderAccountInternalError(w, r, "register", err)
		return
	}
	h.renderAccountPage(w, r, http.StatusOK, "Create account", "/register", func(page layouts.Page) templ.Component {
		return pages.Register(pages.RegisterData{Page: page, Disabled: !enabled})
	})
}

func (h *handler) registerSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if appauth.ViewerFromContext(r.Context()).IsAuthenticated() {
		h.redirectWithFlash(w, r, "/", "info", "You are already signed in.")
		return
	}
	if !h.checkRateLimit(w, r, "register", "rate_limit.register_per_hour", 5, time.Hour) {
		return
	}
	enabled, err := h.boolSetting(r.Context(), "registration.enabled", true)
	if err != nil {
		h.renderAccountInternalError(w, r, "register", err)
		return
	}
	if !enabled {
		h.renderStatus(w, r, http.StatusForbidden, "Registration is disabled", "New registrations are currently closed.")
		return
	}
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Create account", "/register", func(page layouts.Page) templ.Component {
			return pages.Register(pages.RegisterData{
				Page:     page,
				Email:    safeFormEmail(email),
				Username: username,
				Error:    message,
			})
		})
	}
	if email == "" || username == "" || password == "" {
		renderError(http.StatusBadRequest, "Email, username, and password are required.")
		return
	}
	if len(email) <= core.MaxEmailLength {
		banned, err := h.loginBanned(r.Context(), email, h.clientIP(r), "")
		if err != nil {
			h.renderAccountInternalError(w, r, "register_ban_check", err)
			return
		}
		if banned {
			renderError(http.StatusForbidden, "Registration is unavailable for this account or network.")
			return
		}
	}
	result, err := svc.Register(r.Context(), core.RegisterCommand{
		Email:     email,
		Username:  username,
		Password:  password,
		UserAgent: r.UserAgent(),
		IP:        h.clientIP(r),
	})
	if err != nil {
		switch {
		case errors.Is(err, core.ErrEmailExists):
			renderError(http.StatusBadRequest, "That email address is already registered.")
		case errors.Is(err, core.ErrUsernameExists):
			renderError(http.StatusBadRequest, "That username is already taken.")
		case errors.Is(err, core.ErrInvalidInput):
			renderError(http.StatusBadRequest, "Enter a valid email address, a username of 3–30 letters, numbers, underscores, or hyphens, and a password of at least 8 characters and at most 1024 characters.")
		default:
			h.renderAccountInternalError(w, r, "register", err)
		}
		return
	}
	h.auth.SetSession(w, result)
	h.ensureAccountDefaults(r.Context(), string(result.User.ID))
	if theme, ok := h.cookieTheme(r); ok && theme != "system" {
		if err := h.updateUserTheme(r.Context(), string(result.User.ID), theme); err != nil {
			h.logger.Warn("apply guest theme failed", "user_id", string(result.User.ID), "error", err)
		}
	}
	h.syncThemeCookieFromStore(w, r, string(result.User.ID))
	h.redirectWithFlash(w, r, "/", "success", fmt.Sprintf("Welcome, %s! Check your email to verify your account.", result.User.Username))
}

func (h *handler) loginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	if appauth.ViewerFromContext(r.Context()).IsAuthenticated() {
		h.redirectWithFlash(w, r, "/", "info", "You are already signed in.")
		return
	}
	next := safeNext(r.URL.Query().Get("next"))
	h.renderAccountPage(w, r, http.StatusOK, "Log in", "/login", func(page layouts.Page) templ.Component {
		return pages.Login(pages.LoginData{Page: page, Next: next})
	})
}

func (h *handler) loginSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if !h.checkRateLimit(w, r, "login", "rate_limit.login_per_minute", 10, time.Minute) {
		return
	}
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	next := safeNext(r.PostFormValue("next"))
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Log in", "/login", func(page layouts.Page) templ.Component {
			return pages.Login(pages.LoginData{Page: page, Email: safeFormEmail(email), Next: next, Error: message})
		})
	}
	if email == "" || password == "" {
		renderError(http.StatusBadRequest, "Email and password are required.")
		return
	}
	result, err := svc.Login(r.Context(), core.LoginCommand{
		Email:     email,
		Password:  password,
		UserAgent: r.UserAgent(),
		IP:        h.clientIP(r),
	})
	if err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidCredentials), errors.Is(err, core.ErrInvalidInput):
			renderError(http.StatusUnauthorized, "Invalid email or password.")
		default:
			h.renderAccountInternalError(w, r, "login", err)
		}
		return
	}
	banned, err := h.loginBanned(r.Context(), email, h.clientIP(r), string(result.User.ID))
	if err != nil {
		h.renderAccountInternalError(w, r, "login", err)
		return
	}
	if banned {
		if logoutErr := svc.Logout(r.Context(), result.Token); logoutErr != nil && !errors.Is(logoutErr, core.ErrSessionNotFound) {
			h.renderAccountInternalError(w, r, "login_ban_revoke", logoutErr)
			return
		}
		renderError(http.StatusForbidden, "Sign-in is unavailable for this account or network.")
		return
	}
	h.auth.SetSession(w, result)
	h.ensureAccountDefaults(r.Context(), string(result.User.ID))
	h.syncThemeCookieFromStore(w, r, string(result.User.ID))
	location := next
	if location == "" {
		location = "/"
	}
	h.redirectWithFlash(w, r, location, "success", fmt.Sprintf("Welcome back, %s.", result.User.Username))
}

// loginBanned revalidates active bans under the shared ban gate after the auth
// service creates a session. Ban creation and login finalization serialize on
// the same gate, so a ban committed before this check revokes/rejects the new
// session and a ban committed after it revokes the session during creation.
func (h *handler) loginBanned(ctx context.Context, email, ip, userID string) (bool, error) {
	if h.store == nil {
		return false, nil
	}
	var banned bool
	err := h.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.LockBanGate(ctx); err != nil {
			return err
		}
		var err error
		banned, err = tx.HasActiveBan(ctx, store.BanCheck{
			UserID: userID,
			Email:  email,
			IP:     ip,
		}, time.Now().UTC())
		return err
	})
	return banned, err
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if h.auth != nil {
		if err := h.auth.Logout(r.Context(), w, r); err != nil {
			h.renderAccountInternalError(w, r, "logout", err)
			return
		}
	}
	h.redirectWithFlash(w, r, "/", "info", "You have been logged out.")
}

func (h *handler) verifyEmailForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" || len(token) > core.MaxTokenLength {
		h.renderAccountPage(w, r, http.StatusBadRequest, "Verify email", "/verify-email", func(page layouts.Page) templ.Component {
			return pages.VerifyEmail(pages.VerifyEmailData{Page: page, Error: "This verification link is missing or invalid."})
		})
		return
	}
	h.renderAccountPage(w, r, http.StatusOK, "Verify email", "/verify-email", func(page layouts.Page) templ.Component {
		return pages.VerifyEmail(pages.VerifyEmailData{Page: page, Token: token, HasToken: true})
	})
}

func (h *handler) verifyEmailSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	token := strings.TrimSpace(r.PostFormValue("token"))
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Verify email", "/verify-email", func(page layouts.Page) templ.Component {
			return pages.VerifyEmail(pages.VerifyEmailData{Page: page, Error: message})
		})
	}
	if token == "" || len(token) > core.MaxTokenLength {
		renderError(http.StatusBadRequest, "This verification link is missing or invalid.")
		return
	}
	result, err := svc.VerifyEmail(r.Context(), core.VerifyEmailCommand{Token: token})
	if err != nil {
		switch {
		case isTokenError(err):
			renderError(http.StatusBadRequest, "This verification link is invalid or has expired.")
		case errors.Is(err, core.ErrInvalidInput):
			renderError(http.StatusBadRequest, "This verification link is invalid or has expired.")
		default:
			h.renderAccountInternalError(w, r, "verify_email", err)
		}
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	location := "/login"
	message := "Your email address has been verified."
	if viewer.IsAuthenticated() {
		location = "/"
		if viewer.User.ID != result.User.ID {
			message = "The email address has been verified."
		}
	}
	h.redirectWithFlash(w, r, location, "success", message)
}

func (h *handler) resendVerificationForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	email := ""
	if viewer := appauth.ViewerFromContext(r.Context()); viewer.IsAuthenticated() {
		email = viewer.User.Email
	}
	h.renderAccountPage(w, r, http.StatusOK, "Resend verification", "/resend-verification", func(page layouts.Page) templ.Component {
		return pages.ResendVerification(pages.ResendVerificationData{Page: page, Email: email})
	})
}

func (h *handler) resendVerificationSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if !h.checkRateLimit(w, r, "verification_resend", "rate_limit.verification_resend_per_hour", 5, time.Hour) {
		return
	}
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Resend verification", "/resend-verification", func(page layouts.Page) templ.Component {
			return pages.ResendVerification(pages.ResendVerificationData{Page: page, Email: safeFormEmail(email), Error: message})
		})
	}
	if email == "" || len(email) > core.MaxEmailLength {
		renderError(http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	if err := svc.ResendVerificationEmail(r.Context(), core.ResendVerificationEmailCommand{Email: email}); err != nil {
		if errors.Is(err, core.ErrInvalidInput) {
			renderError(http.StatusBadRequest, "Enter a valid email address.")
		} else {
			h.renderAccountInternalError(w, r, "resend_verification", err)
		}
		return
	}
	h.redirectWithFlash(w, r, "/resend-verification", "success", "If that account exists and needs verification, a new verification email has been sent.")
}

func (h *handler) forgotPasswordForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	h.renderAccountPage(w, r, http.StatusOK, "Forgot password", "/forgot-password", func(page layouts.Page) templ.Component {
		return pages.ForgotPassword(pages.ForgotPasswordData{Page: page})
	})
}

func (h *handler) forgotPasswordSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if !h.checkRateLimit(w, r, "password_reset", "rate_limit.password_reset_per_hour", 5, time.Hour) {
		return
	}
	_ = r.ParseForm()
	email := strings.TrimSpace(r.PostFormValue("email"))
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Forgot password", "/forgot-password", func(page layouts.Page) templ.Component {
			return pages.ForgotPassword(pages.ForgotPasswordData{Page: page, Email: safeFormEmail(email), Error: message})
		})
	}
	if email == "" || len(email) > core.MaxEmailLength {
		renderError(http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	if err := svc.ForgotPassword(r.Context(), core.ForgotPasswordCommand{Email: email}); err != nil {
		if errors.Is(err, core.ErrInvalidInput) {
			renderError(http.StatusBadRequest, "Enter a valid email address.")
		} else {
			h.renderAccountInternalError(w, r, "forgot_password", err)
		}
		return
	}
	h.redirectWithFlash(w, r, "/forgot-password", "success", "If an account exists for that email address, a password reset link has been sent.")
}

func (h *handler) resetPasswordForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" || len(token) > core.MaxTokenLength {
		h.renderAccountPage(w, r, http.StatusBadRequest, "Reset password", "/reset-password", func(page layouts.Page) templ.Component {
			return pages.ResetPassword(pages.ResetPasswordData{Page: page, Error: "This password reset link is missing or invalid."})
		})
		return
	}
	h.renderAccountPage(w, r, http.StatusOK, "Reset password", "/reset-password", func(page layouts.Page) templ.Component {
		return pages.ResetPassword(pages.ResetPasswordData{Page: page, Token: token, HasToken: true})
	})
}

func (h *handler) resetPasswordSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if !h.checkRateLimit(w, r, "password_reset", "rate_limit.password_reset_per_hour", 5, time.Hour) {
		return
	}
	_ = r.ParseForm()
	token := strings.TrimSpace(r.PostFormValue("token"))
	newPassword := r.PostFormValue("new_password")
	renderInvalid := func() {
		h.renderAccountPage(w, r, http.StatusBadRequest, "Reset password", "/reset-password", func(page layouts.Page) templ.Component {
			return pages.ResetPassword(pages.ResetPasswordData{Page: page, Error: "This password reset link is invalid or has expired."})
		})
	}
	renderFormError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Reset password", "/reset-password", func(page layouts.Page) templ.Component {
			return pages.ResetPassword(pages.ResetPasswordData{Page: page, Token: token, HasToken: true, Error: message})
		})
	}
	if token == "" || len(token) > core.MaxTokenLength {
		renderInvalid()
		return
	}
	if newPassword == "" {
		renderFormError(http.StatusBadRequest, "Enter a new password.")
		return
	}
	if _, err := svc.ResetPassword(r.Context(), core.ResetPasswordCommand{Token: token, NewPassword: newPassword}); err != nil {
		switch {
		case isTokenError(err):
			renderInvalid()
		case errors.Is(err, core.ErrInvalidInput):
			renderFormError(http.StatusBadRequest, "Use a new password of at least 8 characters and at most 1024 characters.")
		default:
			h.renderAccountInternalError(w, r, "reset_password", err)
		}
		return
	}
	if h.auth != nil {
		h.auth.ClearSession(w)
	}
	h.redirectWithFlash(w, r, "/login", "success", "Your password has been reset. Please log in with your new password.")
}

func (h *handler) requireAuthenticated(w http.ResponseWriter, r *http.Request) (*appauth.Viewer, bool) {
	viewer := appauth.ViewerFromContext(r.Context())
	if viewer.IsAuthenticated() {
		return viewer, true
	}
	location := "/login"
	if r.Method == http.MethodGet {
		if next := safeNext(r.URL.Path); next != "" {
			location += "?next=" + url.QueryEscape(next)
		}
	}
	h.redirectWithFlash(w, r, location, "info", "Please sign in to continue.")
	return nil, false
}

func (h *handler) settingsAccount(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if r.PostFormValue("action") == "confirm_email_change" {
			h.confirmEmailChangeSubmit(w, r)
			return
		}
	}
	if r.Method == http.MethodGet && r.URL.Query().Has("token") {
		h.confirmEmailChangeForm(w, r)
		return
	}
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		h.renderAccountPage(w, r, http.StatusOK, "Account settings", "/settings/account", func(page layouts.Page) templ.Component {
			return pages.SettingsAccount(pages.SettingsAccountData{
				Page:     page,
				Username: viewer.User.Username,
				Email:    viewer.User.Email,
			})
		})
		return
	}
	_ = r.ParseForm()
	renderError := func(status int, username, newEmail, usernameError, emailError string) {
		h.renderAccountPage(w, r, status, "Account settings", "/settings/account", func(page layouts.Page) templ.Component {
			return pages.SettingsAccount(pages.SettingsAccountData{
				Page:          page,
				Username:      username,
				Email:         viewer.User.Email,
				NewEmail:      safeFormEmail(newEmail),
				UsernameError: usernameError,
				EmailError:    emailError,
			})
		})
	}
	switch r.PostFormValue("action") {
	case "username":
		username := strings.TrimSpace(r.PostFormValue("username"))
		if username == "" {
			renderError(http.StatusBadRequest, username, "", "Enter a username.", "")
			return
		}
		if _, err := svc.UpdateUsername(r.Context(), viewer.User.ID, username); err != nil {
			switch {
			case errors.Is(err, core.ErrInvalidInput):
				renderError(http.StatusBadRequest, username, "", "Usernames must be 3–30 characters using letters, numbers, underscores, or hyphens.", "")
			case errors.Is(err, core.ErrUsernameExists):
				renderError(http.StatusBadRequest, username, "", "That username is already taken.", "")
			default:
				h.renderAccountInternalError(w, r, "update_username", err)
			}
			return
		}
		h.redirectWithFlash(w, r, "/settings/account", "success", "Your username has been updated.")
	case "email":
		newEmail := strings.TrimSpace(r.PostFormValue("new_email"))
		password := r.PostFormValue("password")
		if newEmail == "" || password == "" {
			renderError(http.StatusBadRequest, viewer.User.Username, newEmail, "", "Enter a new email address and your current password.")
			return
		}
		if !h.checkRateLimit(w, r, "email_change", "rate_limit.email_change_per_hour", 5, time.Hour) {
			return
		}
		err := svc.InitiateEmailChange(r.Context(), core.ChangeEmailCommand{
			UserID:   viewer.User.ID,
			Password: password,
			NewEmail: newEmail,
		})
		if err != nil {
			switch {
			case errors.Is(err, core.ErrInvalidCredentials):
				renderError(http.StatusUnauthorized, viewer.User.Username, newEmail, "", "Your current password is incorrect.")
			case errors.Is(err, core.ErrEmailExists):
				renderError(http.StatusBadRequest, viewer.User.Username, newEmail, "", "That email address is already in use.")
			case errors.Is(err, core.ErrInvalidInput):
				renderError(http.StatusBadRequest, viewer.User.Username, newEmail, "", "Enter a valid new email address.")
			default:
				h.renderAccountInternalError(w, r, "initiate_email_change", err)
			}
			return
		}
		h.redirectWithFlash(w, r, "/settings/account", "success", "Check the new email address for a confirmation link. We also notified your current address.")
	default:
		renderError(http.StatusBadRequest, viewer.User.Username, "", "", "Choose an account setting to update.")
	}
}

func (h *handler) confirmEmailChangeForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authService(w, r); !ok {
		return
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" || len(token) > core.MaxTokenLength {
		h.renderAccountPage(w, r, http.StatusBadRequest, "Confirm email change", "/settings/account", func(page layouts.Page) templ.Component {
			return pages.ConfirmEmailChange(pages.ConfirmEmailChangeData{Page: page, Error: "This confirmation link is missing or invalid."})
		})
		return
	}
	h.renderAccountPage(w, r, http.StatusOK, "Confirm email change", "/settings/account", func(page layouts.Page) templ.Component {
		return pages.ConfirmEmailChange(pages.ConfirmEmailChangeData{Page: page, Token: token, HasToken: true})
	})
}

func (h *handler) confirmEmailChangeSubmit(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	token := strings.TrimSpace(r.PostFormValue("token"))
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Confirm email change", "/settings/account", func(page layouts.Page) templ.Component {
			return pages.ConfirmEmailChange(pages.ConfirmEmailChangeData{Page: page, Error: message})
		})
	}
	if token == "" || len(token) > core.MaxTokenLength {
		renderError(http.StatusBadRequest, "This confirmation link is missing or invalid.")
		return
	}
	result, err := svc.ConfirmEmailChange(r.Context(), core.ConfirmEmailChangeCommand{Token: token})
	if err != nil {
		switch {
		case isTokenError(err):
			renderError(http.StatusBadRequest, "This confirmation link is invalid or has expired.")
		case errors.Is(err, core.ErrEmailExists):
			renderError(http.StatusBadRequest, "That email address is no longer available.")
		case errors.Is(err, core.ErrInvalidInput):
			renderError(http.StatusBadRequest, "That email address could not be updated.")
		default:
			h.renderAccountInternalError(w, r, "confirm_email_change", err)
		}
		return
	}
	if viewer := appauth.ViewerFromContext(r.Context()); viewer.IsAuthenticated() {
		if viewer.User.ID != result.User.ID {
			h.redirectWithFlash(w, r, "/", "success", "The email address has been updated and verified.")
			return
		}
		h.redirectWithFlash(w, r, "/settings/account", "success", "Your email address has been updated and verified.")
		return
	}
	h.redirectWithFlash(w, r, "/login", "success", "Your email address has been updated. Please log in with your new address.")
}

func (h *handler) settingsPassword(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		h.renderAccountPage(w, r, http.StatusOK, "Change password", "/settings/password", func(page layouts.Page) templ.Component {
			return pages.SettingsPassword(pages.SettingsPasswordData{Page: page})
		})
		return
	}
	_ = r.ParseForm()
	currentPassword := r.PostFormValue("current_password")
	newPassword := r.PostFormValue("new_password")
	renderError := func(status int, message string) {
		h.renderAccountPage(w, r, status, "Change password", "/settings/password", func(page layouts.Page) templ.Component {
			return pages.SettingsPassword(pages.SettingsPasswordData{Page: page, Error: message})
		})
	}
	if currentPassword == "" || newPassword == "" {
		renderError(http.StatusBadRequest, "Enter your current and new password.")
		return
	}
	if !h.checkRateLimit(w, r, "change_password", "rate_limit.change_password_per_minute", 5, time.Minute) {
		return
	}
	if _, err := svc.ChangePassword(r.Context(), core.ChangePasswordCommand{
		UserID:          viewer.User.ID,
		CurrentPassword: currentPassword,
		NewPassword:     newPassword,
	}); err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidCredentials):
			renderError(http.StatusUnauthorized, "Your current password is incorrect.")
		case errors.Is(err, core.ErrInvalidInput):
			renderError(http.StatusBadRequest, "Use a new password of at least 8 characters and at most 1024 characters.")
		default:
			h.renderAccountInternalError(w, r, "change_password", err)
		}
		return
	}
	if h.auth != nil {
		h.auth.ClearSession(w)
	}
	h.redirectWithFlash(w, r, "/login", "success", "Your password has been changed. Please sign in again.")
}

func (h *handler) revokeAllSessions(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	svc, ok := h.authService(w, r)
	if !ok {
		return
	}
	if err := svc.RevokeSessionsByUser(r.Context(), viewer.User.ID); err != nil {
		h.renderAccountInternalError(w, r, "revoke_sessions", err)
		return
	}
	if h.auth != nil {
		h.auth.ClearSession(w)
	}
	h.redirectWithFlash(w, r, "/login", "success", "All sessions have been revoked. Please sign in again.")
}
