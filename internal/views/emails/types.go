// Package emails contains server-rendered transactional email templates.
package emails

// VerificationData is rendered into the verification email.
type VerificationData struct {
	SiteName string
	Username string
	Link     string
}

// PasswordResetData is rendered into the password reset email.
type PasswordResetData struct {
	SiteName string
	Username string
	Link     string
}

// EmailChangeData is rendered into the new-address confirmation email.
type EmailChangeData struct {
	SiteName string
	Username string
	NewEmail string
	Link     string
}

// EmailChangeAlertData is rendered into the old-address alert email.
type EmailChangeAlertData struct {
	SiteName string
	Username string
	NewEmail string
}
