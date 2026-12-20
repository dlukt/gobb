package pages

import "github.com/dlukt/gobb/internal/views/layouts"

// AdminSettingsData is the site settings administration page model.
type AdminSettingsData struct {
	Page    layouts.Page
	Values  map[string]string
	Checked map[string]bool
	Errors  map[string]string
}

// Value returns the submitted or stored value for a setting field.
func (d AdminSettingsData) Value(key string) string {
	return d.Values[key]
}

// CheckedValue reports whether a boolean setting checkbox is checked.
func (d AdminSettingsData) CheckedValue(key string) bool {
	return d.Checked[key]
}

// Error returns the validation message for a setting field.
func (d AdminSettingsData) Error(key string) string {
	return d.Errors[key]
}
