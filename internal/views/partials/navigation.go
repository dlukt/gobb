package partials

// Breadcrumb is one item in a breadcrumb trail.
type Breadcrumb struct {
	Label string
	Href  string
}

// PaginationData describes previous/next links for a paginated list.
type PaginationData struct {
	Page       int64
	TotalPages int64
	PrevHref   string
	NextHref   string
}
