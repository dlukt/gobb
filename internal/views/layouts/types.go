package layouts

import (
	"net/url"
	"strings"

	"github.com/dlukt/gobb/utils"
)

// Flash is a one-time user-facing message displayed by the base layout.
type Flash struct {
	Kind    string
	Message string
}

// Viewer describes the authenticated visitor for navigation and page chrome.
type Viewer struct {
	Authenticated            bool
	Admin                    bool
	Verified                 bool
	CanWrite                 bool
	RequireEmailVerification bool
	UserID                   string
	Username                 string
}

// ProfileHref returns the canonical path for the viewer's public profile.
func (v Viewer) ProfileHref() string {
	if v.UserID == "" {
		return "/settings/profile"
	}
	return "/u/" + url.PathEscape(v.UserID) + "-" + url.PathEscape(v.Username)
}

// Page carries the shared metadata and chrome state for a document.
type Page struct {
	Title       string
	Description string
	Canonical   string
	SiteName    string
	Tagline     string
	ActivePath  string
	Theme       string
	Viewer      Viewer
	Flash       *Flash
}

// HTMLClass returns the root element class for the selected theme.
func (p Page) HTMLClass() string {
	switch p.Theme {
	case "dark":
		return "dark"
	case "light":
		return "light"
	default:
		return ""
	}
}

// SettingsActive reports whether ActivePath points into the settings area.
func (p Page) SettingsActive() bool {
	return strings.HasPrefix(p.ActivePath, "/settings/")
}

const navLinkBase = "rounded-md px-2.5 py-1.5 text-sm font-medium transition-colors hover:bg-muted hover:text-foreground"

// NavLinkClass returns the active or inactive navigation link classes.
func NavLinkClass(active bool) string {
	if active {
		return utils.CN(navLinkBase, "bg-muted text-foreground")
	}
	return utils.CN(navLinkBase, "text-muted-foreground")
}
