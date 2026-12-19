package pages

import "github.com/dlukt/gobb/internal/views/layouts"

// AdminBanRow is one ban entry in the administration list.
type AdminBanRow struct {
	ID           int64
	TargetLabel  string
	Reason       string
	Status       string
	IsActive     bool
	CreatedAt    string
	CreatedBy    string
	ExpiresAt    string
	RevokedAt    string
	RevokedBy    string
	RevokeAction string
}

// AdminBanValues holds submitted ban form values.
type AdminBanValues struct {
	User      string
	Email     string
	IP        string
	Reason    string
	ExpiresAt string
}

// AdminBanErrors holds ban form field errors.
type AdminBanErrors struct {
	Target    string
	User      string
	Email     string
	IP        string
	Reason    string
	ExpiresAt string
}

// AdminBansData is the ban administration page model.
type AdminBansData struct {
	Page   layouts.Page
	Bans   []AdminBanRow
	Values AdminBanValues
	Errors AdminBanErrors
	Error  string
}
