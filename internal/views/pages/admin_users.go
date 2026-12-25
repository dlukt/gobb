package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// AdminUserRow is one account row in the user administration list.
type AdminUserRow struct {
	ID          string
	Username    string
	Email       string
	Role        string
	IsVerified  bool
	IsAdmin     bool
	CreatedAt   string
	LastLoginAt string
	DetailHref  string
	ProfileHref string
}

// AdminUsersData is the user administration list and search page model.
type AdminUsersData struct {
	Page       layouts.Page
	Query      string
	Users      []AdminUserRow
	First      int64
	Last       int64
	Total      int64
	Pagination partials.PaginationData
}

// AdminUserGroupRow is one group membership row on the user detail page.
type AdminUserGroupRow struct {
	ID           int64
	Name         string
	Slug         string
	IsSystem     bool
	EditHref     string
	RemoveAction string
}

// AdminUserDetailData is the user administration detail page model.
type AdminUserDetailData struct {
	Page              layouts.Page
	UserID            string
	Username          string
	Email             string
	Role              string
	IsVerified        bool
	IsAdmin           bool
	CreatedAt         string
	LastLoginAt       string
	VerifiedAt        string
	PublicProfileHref string
	Bio               string
	Location          string
	Website           string
	PostCount         int64
	TopicCount        int64
	Groups            []AdminUserGroupRow
	AvailableGroups   []Option
	UsernameValue     string
	UsernameError     string
	RoleValue         string
	RoleOptions       []Option
	RoleError         string
	GroupError        string
	BanReason         string
	BanExpires        string
	BanError          string
}
