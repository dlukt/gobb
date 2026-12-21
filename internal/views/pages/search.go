package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// SearchResultItem is one result entry in the search results list.
type SearchResultItem struct {
	TopicTitle    string
	TopicHref     string
	ForumTitle    string
	ForumHref     string
	CategoryTitle string
	CategoryHref  string
	AuthorName    string
	AuthorHref    string
	PostedAt      string
	PostNumber    int64
	ExcerptHTML   string
}

// SearchData is the search form and results page model.
type SearchData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Query       string
	QueryError  string
	Forum       string
	ForumError  string
	Forums      []Option
	Author      string
	Sort        string
	SortOptions []Option
	HasSearched bool
	Results     []SearchResultItem
	Total       int64
	Pagination  partials.PaginationData
}
