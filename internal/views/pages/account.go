package pages

import (
	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/views/layouts"
)

// LoginData is the login form page model.
type LoginData struct {
	Page  layouts.Page
	Email string
	Next  string
	Error string
}

// RegisterData is the registration form page model.
type RegisterData struct {
	Page     layouts.Page
	Email    string
	Username string
	Error    string
	Disabled bool
}

// VerifyEmailData is the email verification confirmation page model.
type VerifyEmailData struct {
	Page     layouts.Page
	Token    string
	Error    string
	HasToken bool
}

// ResendVerificationData is the verification resend request page model.
type ResendVerificationData struct {
	Page  layouts.Page
	Email string
	Error string
}

// ForgotPasswordData is the password reset request page model.
type ForgotPasswordData struct {
	Page  layouts.Page
	Email string
	Error string
}

// ResetPasswordData is the password reset form page model.
type ResetPasswordData struct {
	Page     layouts.Page
	Token    string
	Error    string
	HasToken bool
}

// SettingsAccountData is the account username/email settings page model.
type SettingsAccountData struct {
	Page          layouts.Page
	Username      string
	Email         string
	NewEmail      string
	UsernameError string
	EmailError    string
}

// ConfirmEmailChangeData is the email change confirmation page model.
type ConfirmEmailChangeData struct {
	Page     layouts.Page
	Token    string
	Error    string
	HasToken bool
}

// SettingsPasswordData is the change password page model.
type SettingsPasswordData struct {
	Page  layouts.Page
	Error string
}

func inputAttributes(autocomplete, describedBy string, invalid bool) templ.Attributes {
	attrs := templ.Attributes{}
	if autocomplete != "" {
		attrs["autocomplete"] = autocomplete
	}
	if describedBy != "" {
		attrs["aria-describedby"] = describedBy
	}
	if invalid {
		attrs["aria-invalid"] = "true"
	}
	return attrs
}

func inputDescribedBy(hintID, errorID string, hasError bool) string {
	if !hasError || errorID == "" {
		return hintID
	}
	if hintID == "" {
		return errorID
	}
	return hintID + " " + errorID
}
