package pages

import (
	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/views/layouts"
)

// AdminCategoryRow is one category entry in the administration list.
type AdminCategoryRow struct {
	ID             int64
	Title          string
	Slug           string
	Description    string
	IsVisible      bool
	ForumCount     int64
	EditHref       string
	MoveUpAction   string
	MoveDownAction string
	DeleteAction   string
	CanMoveUp      bool
	CanMoveDown    bool
}

// AdminCategoryValues holds submitted category form values.
type AdminCategoryValues struct {
	Title       string
	Slug        string
	Description string
	IsVisible   bool
}

// AdminCategoryErrors holds category form field errors.
type AdminCategoryErrors struct {
	Title       string
	Slug        string
	Description string
}

// AdminCategoriesData is the category administration list page model.
type AdminCategoriesData struct {
	Page         layouts.Page
	Categories   []AdminCategoryRow
	CreateValues AdminCategoryValues
	CreateErrors AdminCategoryErrors
}

// AdminCategoryEditData is the category edit form page model.
type AdminCategoryEditData struct {
	Page       layouts.Page
	CategoryID int64
	Values     AdminCategoryValues
	Errors     AdminCategoryErrors
	Action     string
	CancelHref string
}

// AdminForumRow is one forum entry in the administration list.
type AdminForumRow struct {
	ID             int64
	Title          string
	Slug           string
	Description    string
	ParentTitle    string
	IsSubforum     bool
	IsArchived     bool
	TopicCount     int64
	EditHref       string
	MoveUpAction   string
	MoveDownAction string
	DeleteAction   string
	CanMoveUp      bool
	CanMoveDown    bool
}

// AdminForumGroup is a category section on the forum administration list.
type AdminForumGroup struct {
	CategoryTitle string
	CategoryHref  string
	Rows          []AdminForumRow
}

// AdminForumValues holds submitted forum form values.
type AdminForumValues struct {
	CategoryID    string
	ParentForumID string
	Title         string
	Slug          string
	Description   string
	IsArchived    bool
	IsPrivate     bool
}

// AdminForumErrors holds forum form field errors.
type AdminForumErrors struct {
	CategoryID    string
	ParentForumID string
	Title         string
	Slug          string
	Description   string
}

// AdminForumsData is the forum administration list page model.
type AdminForumsData struct {
	Page         layouts.Page
	Groups       []AdminForumGroup
	Categories   []Option
	ParentForums []Option
	CreateValues AdminForumValues
	CreateErrors AdminForumErrors
}

// AdminForumEditData is the forum edit form page model.
type AdminForumEditData struct {
	Page         layouts.Page
	ForumID      int64
	ForumTitle   string
	Values       AdminForumValues
	Errors       AdminForumErrors
	Categories   []Option
	ParentForums []Option
	Action       string
	CancelHref   string
}

func adminInputAttributes(id, hint, errorMessage string) templ.Attributes {
	hintID := ""
	if hint != "" {
		hintID = id + "-hint"
	}
	return inputAttributes("", inputDescribedBy(hintID, id+"-error", errorMessage != ""), errorMessage != "")
}

func adminForumRowClass(subforum bool) string {
	const baseClass = "flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-start sm:justify-between"
	if subforum {
		return baseClass + " ml-6 border-l-2 border-border pl-3"
	}
	return baseClass
}
