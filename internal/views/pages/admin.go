package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
)

// AdminDashboardData is the administration landing page model.
type AdminDashboardData struct {
	Page      layouts.Page
	AdminName string
}

// AdminSectionPlaceholderData is the shell page model for a section whose
// management tools arrive in a later task.
type AdminSectionPlaceholderData struct {
	Page    layouts.Page
	Section layouts.AdminSection
}
