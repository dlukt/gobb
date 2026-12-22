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
	Title               string
	Description         string
	Canonical           string
	SiteName            string
	Tagline             string
	ActivePath          string
	CurrentPath         string
	Theme               string
	Viewer              Viewer
	UnreadNotifications int64
	Flash               *Flash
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

// ThemeLabel returns a human-readable label for the selected theme.
func (p Page) ThemeLabel() string {
	switch p.Theme {
	case "dark":
		return "Dark"
	case "light":
		return "Light"
	default:
		return "System"
	}
}

// NextTheme returns the next preference in the system -> light -> dark cycle.
func (p Page) NextTheme() string {
	switch p.Theme {
	case "light":
		return "dark"
	case "dark":
		return "system"
	default:
		return "light"
	}
}

// ThemeNext returns the path to return to after changing the theme.
func (p Page) ThemeNext() string {
	if p.CurrentPath != "" {
		return p.CurrentPath
	}
	if p.ActivePath != "" {
		return p.ActivePath
	}
	return "/"
}

// SettingsActive reports whether ActivePath points into the settings area.
func (p Page) SettingsActive() bool {
	return strings.HasPrefix(p.ActivePath, "/settings/")
}

// MessagesActive reports whether ActivePath points into the private-message area.
func (p Page) MessagesActive() bool {
	return p.ActivePath == "/messages" || strings.HasPrefix(p.ActivePath, "/messages/")
}

// AdminActive reports whether ActivePath points into the administration area.
func (p Page) AdminActive() bool {
	return p.ActivePath == "/admin" || strings.HasPrefix(p.ActivePath, "/admin/")
}

// AdminSectionActive reports whether ActivePath points at an admin section.
func (p Page) AdminSectionActive(href string) bool {
	if href == "" {
		return false
	}
	return p.ActivePath == href || strings.HasPrefix(p.ActivePath, href+"/")
}

// AdminSection describes one administration navigation destination.
type AdminSection struct {
	Key         string
	Label       string
	Description string
	Href        string
}

// AdminSections lists the administration panel sections in navigation order.
var AdminSections = []AdminSection{
	{Key: "categories", Label: "Categories", Description: "Create, edit, reorder, and manage visibility of board categories.", Href: "/admin/categories"},
	{Key: "forums", Label: "Forums", Description: "Manage forums, subforums, permissions, and archive state.", Href: "/admin/forums"},
	{Key: "groups", Label: "Groups", Description: "Manage groups, membership, and global or forum permissions.", Href: "/admin/groups"},
	{Key: "users", Label: "Users", Description: "Search users and manage roles, usernames, sessions, and groups.", Href: "/admin/users"},
	{Key: "ranks", Label: "Ranks", Description: "Configure rank titles and post-count thresholds.", Href: "/admin/ranks"},
	{Key: "bans", Label: "Bans", Description: "Review and manage user, email, and IP bans.", Href: "/admin/bans"},
	{Key: "reports", Label: "Reports", Description: "Review the moderation report queue.", Href: "/admin/reports"},
	{Key: "settings", Label: "Settings", Description: "Edit site identity, registration, pagination, posting, and limit settings.", Href: "/admin/settings"},
	{Key: "audit", Label: "Audit log", Description: "Inspect administrative and moderation audit entries.", Href: "/admin/audit"},
	{Key: "maintenance", Label: "Maintenance", Description: "Run counter recounts, search reindexing, and upload cleanup.", Href: "/admin/maintenance"},
}

// AdminPage is the shared data model for pages using the administration layout.
type AdminPage struct {
	Page        Page
	Heading     string
	Description string
}

const navLinkBase = "rounded-md px-2.5 py-1.5 text-sm font-medium transition-colors hover:bg-muted hover:text-foreground"

// NavLinkClass returns the active or inactive navigation link classes.
func NavLinkClass(active bool) string {
	if active {
		return utils.CN(navLinkBase, "bg-muted text-foreground")
	}
	return utils.CN(navLinkBase, "text-muted-foreground")
}

const mobileNavLinkBase = "flex min-h-12 min-w-0 flex-1 flex-col items-center justify-center gap-1 rounded-md px-1 py-1.5 text-center text-[0.68rem] font-medium transition-colors"

// MobileNavLinkClass returns the active or inactive bottom navigation classes.
func MobileNavLinkClass(active bool) string {
	if active {
		return utils.CN(mobileNavLinkBase, "bg-muted text-foreground")
	}
	return utils.CN(mobileNavLinkBase, "text-muted-foreground hover:text-foreground")
}
