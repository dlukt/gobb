package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// NewTopicData is the new topic form page model.
type NewTopicData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	ForumTitle  string
	ForumHref   string
	Action      string
	Title       string
	Body        string
	TitleError  string
	BodyError   string
}
