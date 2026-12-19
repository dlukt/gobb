package pages

import "github.com/dlukt/gobb/internal/views/layouts"

// AdminRankRow is one rank entry in the administration list.
type AdminRankRow struct {
	ID           int64
	Title        string
	MinPosts     int64
	EditHref     string
	DeleteAction string
}

// AdminRankValues holds submitted rank form values.
type AdminRankValues struct {
	Title    string
	MinPosts string
}

// AdminRankErrors holds rank form field errors.
type AdminRankErrors struct {
	Title    string
	MinPosts string
}

// AdminRanksData is the rank administration list page model.
type AdminRanksData struct {
	Page         layouts.Page
	Ranks        []AdminRankRow
	CreateValues AdminRankValues
	CreateErrors AdminRankErrors
}

// AdminRankEditData is the rank edit form page model.
type AdminRankEditData struct {
	Page       layouts.Page
	RankID     int64
	Values     AdminRankValues
	Errors     AdminRankErrors
	Action     string
	CancelHref string
}
