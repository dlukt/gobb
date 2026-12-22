package pages

import (
	"fmt"

	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// PublicProfileData is the public member profile page model.
type PublicProfileData struct {
	Page           layouts.Page
	Breadcrumbs    []partials.Breadcrumb
	MarkdownConfig markdown.Config
	UserID         string
	AvatarHref     string
	Username       string
	RankTitle      string
	JoinedAt       string
	Bio            string
	Location       string
	WebsiteHref    string
	SignatureMD    string
	SignatureHTML  string
	PostCount      int64
	TopicCount     int64
	RecentTopics   []ProfileTopicItem
	RecentPosts    []ProfilePostItem
	IsSelf         bool
}

// ProfileTopicItem is one recent topic row on a public profile.
type ProfileTopicItem struct {
	Title      string
	Href       string
	ForumTitle string
	ForumHref  string
	CreatedAt  string
}

// ProfilePostItem is one recent post row on a public profile.
type ProfilePostItem struct {
	TopicTitle string
	Permalink  string
	ForumTitle string
	ForumHref  string
	Excerpt    string
	CreatedAt  string
}

// SettingsProfileData is the profile/signature/preferences form model.
type SettingsProfileData struct {
	Page               layouts.Page
	UserID             string
	AvatarHref         string
	AvatarError        string
	Bio                string
	Location           string
	Website            string
	Signature          string
	Timezone           string
	Theme              string
	PostsPerPage       string
	SignatureMaxLength int64
	MinPostsPerPage    int64
	MaxPostsPerPage    int64
	BioError           string
	LocationError      string
	WebsiteError       string
	SignatureError     string
	TimezoneError      string
	ThemeError         string
	PostsPerPageError  string
}

// SettingsNotificationsData is the notification preferences form model.
type SettingsNotificationsData struct {
	Page             layouts.Page
	AutoSubscribeOwn bool
	NotifyReply      bool
	NotifyQuote      bool
	NotifyMention    bool
	NotifyPM         bool
	Error            string
}

// Option is a select option value/label pair.
type Option struct {
	Value string
	Label string
}

// ThemeOptions are the supported per-user theme preferences.
var ThemeOptions = []Option{
	{Value: "system", Label: "System default"},
	{Value: "light", Label: "Light"},
	{Value: "dark", Label: "Dark"},
}

// CommonTimezones are suggested IANA timezone names for the timezone field.
var CommonTimezones = []string{
	"UTC",
	"Africa/Johannesburg",
	"America/Chicago",
	"America/Denver",
	"America/Los_Angeles",
	"America/New_York",
	"America/Sao_Paulo",
	"Asia/Kolkata",
	"Asia/Singapore",
	"Asia/Tokyo",
	"Australia/Sydney",
	"Europe/Berlin",
	"Europe/London",
	"Europe/Paris",
	"Pacific/Auckland",
}

func signatureHint(maxLength int64) string {
	return fmt.Sprintf("Markdown is supported and sanitized. Maximum %d characters.", maxLength)
}

func profileFieldAttributes(autocomplete, describedBy string, invalid bool, minValue, maxValue string) templ.Attributes {
	attrs := inputAttributes(autocomplete, describedBy, invalid)
	if minValue != "" {
		attrs["min"] = minValue
	}
	if maxValue != "" {
		attrs["max"] = maxValue
	}
	return attrs
}

func timezoneFieldAttributes(describedBy string, invalid bool) templ.Attributes {
	attrs := profileFieldAttributes("off", describedBy, invalid, "", "")
	attrs["list"] = "timezone-options"
	return attrs
}
