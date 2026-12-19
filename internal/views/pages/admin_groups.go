package pages

import (
	"strconv"
	"strings"

	"github.com/dlukt/gobb/internal/views/layouts"
)

// AdminGroupValues holds submitted group form values.
type AdminGroupValues struct {
	Name        string
	Slug        string
	Description string
}

// AdminGroupErrors holds group form field errors.
type AdminGroupErrors struct {
	Name        string
	Slug        string
	Description string
}

// AdminGroupRow is one group entry in the administration list.
type AdminGroupRow struct {
	ID                int64
	Name              string
	Slug              string
	Description       string
	IsSystem          bool
	GlobalPermissions []string
	EditHref          string
	PermissionsHref   string
	DeleteAction      string
}

// AdminGroupsData is the group administration list page model.
type AdminGroupsData struct {
	Page         layouts.Page
	Groups       []AdminGroupRow
	CreateValues AdminGroupValues
	CreateErrors AdminGroupErrors
}

// AdminGroupPermissionOption describes one selectable global permission.
type AdminGroupPermissionOption struct {
	Value       string
	Label       string
	Description string
}

// AdminGroupMemberRow is one group member in the edit page.
type AdminGroupMemberRow struct {
	ID           string
	Username     string
	Email        string
	Role         string
	IsAdmin      bool
	RemoveAction string
}

// AdminGroupEditData is the group edit page model.
type AdminGroupEditData struct {
	Page                    layouts.Page
	GroupID                 int64
	Name                    string
	Slug                    string
	IsSystem                bool
	Values                  AdminGroupValues
	Errors                  AdminGroupErrors
	GlobalPermissionOptions []AdminGroupPermissionOption
	GlobalPermissions       map[string]bool
	GlobalError             string
	Members                 []AdminGroupMemberRow
	MemberInput             string
	MemberError             string
	PermissionsHref         string
	DeleteAction            string
	CancelHref              string
	CanDelete               bool
}

// AdminForumPermissionOption describes one column in the forum permission
// matrix.
type AdminForumPermissionOption struct {
	Value       string
	Label       string
	Description string
}

// AdminForumMatrixRow is one forum row with its current grants.
type AdminForumMatrixRow struct {
	ForumID       int64
	Title         string
	CategoryTitle string
	IsSubforum    bool
	Granted       map[string]bool
}

// AdminForumPermissionsData is the per-forum permission matrix page model.
type AdminForumPermissionsData struct {
	Page       layouts.Page
	GroupID    int64
	GroupName  string
	GroupSlug  string
	Options    []AdminForumPermissionOption
	Rows       []AdminForumMatrixRow
	Error      string
	Action     string
	CancelHref string
}

func forumGrantValue(forumID int64, permission string) string {
	return strconv.FormatInt(forumID, 10) + ":" + permission
}

func int64String(value int64) string {
	return strconv.FormatInt(value, 10)
}

func joinStrings(values []string, separator string) string {
	return strings.Join(values, separator)
}
