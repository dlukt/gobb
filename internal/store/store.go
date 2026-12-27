// Package store defines the persistence interface used by gobb's services.
package store

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("not found")

// ErrInvalidPagination is returned when a limit or offset is negative.
var ErrInvalidPagination = errors.New("invalid pagination")

// Rank is a post-count based member rank.
type Rank struct {
	ID        int64
	Title     string
	MinPosts  int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AdminUser is the account view used by user administration.
type AdminUser struct {
	ID          string
	Username    string
	Email       string
	Role        string
	IsVerified  bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	VerifiedAt  *time.Time
	LastLoginAt *time.Time
}

// Ban is a user, email, or IP ban record.
type Ban struct {
	ID        int64
	UserID    *string
	Email     *string
	IP        *string
	Reason    string
	ExpiresAt *time.Time
	CreatedBy string
	RevokedAt *time.Time
	RevokedBy *string
	CreatedAt time.Time
}

// BanCheck identifies the user, email, and IP to check for an active ban.
type BanCheck struct {
	UserID string
	Email  string
	IP     string
}

// Group is a forum permission group.
type Group struct {
	ID          int64
	Name        string
	Slug        string
	Description string
	IsSystem    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GroupSeed describes a group to create if its slug does not exist yet.
type GroupSeed struct {
	Name        string
	Slug        string
	Description string
	IsSystem    bool
}

// UserAccount is the read-only auth-owned account view needed by group
// membership administration.
type UserAccount struct {
	ID         string
	Username   string
	Email      string
	Role       string
	IsVerified bool
}

// Report status and target constants.
const (
	ReportStatusOpen      = "open"
	ReportStatusResolved  = "resolved"
	ReportStatusDismissed = "dismissed"
	ReportTargetPost      = "post"
)

// Report is a user-submitted report of a post.
type Report struct {
	ID             int64
	ReporterUserID string
	TargetType     string
	TargetID       int64
	Reason         string
	Details        string
	Status         string
	ResolvedBy     *string
	ResolvedAt     *time.Time
	CreatedAt      time.Time
}

// ReportListing combines a report with its target post, topic, and forum
// context for moderation queues.
type ReportListing struct {
	Report           Report
	PostID           int64
	PostTopicID      int64
	PostForumID      int64
	PostAuthorUserID string
	PostNumber       int64
	PostBodyMD       string
	PostDeleted      bool
	TopicID          int64
	TopicTitle       string
	TopicSlug        string
	TopicDeleted     bool
	ForumID          int64
	ForumTitle       string
	ForumSlug        string
}

// ReportFilter narrows a report queue query. An empty Status matches all
// statuses. Reports are returned only from visible forums where ViewerUserID
// has both view and moderate permissions, or from every forum when the viewer
// currently has the administrator role.
type ReportFilter struct {
	Status       string
	ViewerUserID string
	Limit        int64
	Offset       int64
}

// AuditFilter narrows an audit log query. Actor, Action, TargetType, and
// TargetID are case-insensitive substring filters; empty values match all.
type AuditFilter struct {
	Actor        string
	Action       string
	TargetType   string
	TargetID     string
	ViewerUserID string
	Limit        int64
	Offset       int64
}

// AuditEntry is an administrative or moderation action record.
type AuditEntry struct {
	ID          int64
	ActorUserID string
	Action      string
	TargetType  string
	// TargetID is stored as SQL NULL when empty.
	TargetID string
	ForumID  *int64
	// Metadata is a JSON object string.
	Metadata  string
	CreatedAt time.Time
}

// UserAuthState is the current auth-owned role and verification state for a
// user, used to revalidate stale request viewers inside write transactions.
type UserAuthState struct {
	Role       string
	IsVerified bool
	Email      string
}

// UserSummary holds the public author details shown alongside posts.
type UserSummary struct {
	ID              string
	Username        string
	JoinedAt        time.Time
	PostCount       int64
	SignatureMD     string
	SignatureHTML   string
	AvatarKey       *string
	AvatarUpdatedAt *time.Time
}

// UserProfile holds forum-specific profile fields for an auth user.
type UserProfile struct {
	UserID          string
	AvatarKey       *string
	AvatarUpdatedAt *time.Time
	Bio             string
	Location        string
	Website         string
	SignatureMD     string
	SignatureHTML   string
	LastActiveAt    *time.Time
	PostCount       int64
	TopicCount      int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// UserPostCounts holds a user's derived live post and topic counts.
type UserPostCounts struct {
	PostCount  int64
	TopicCount int64
}

// RecentTopic is an authored topic combined with its forum display fields.
type RecentTopic struct {
	Topic      Topic
	ForumTitle string
	ForumSlug  string
}

// RecentPost is an authored post combined with its topic and forum display fields.
type RecentPost struct {
	Post       Post
	TopicTitle string
	TopicSlug  string
	ForumTitle string
	ForumSlug  string
}

// PostSearchDocument is one materialized full-text search index row. Body is
// plain text converted from Markdown before indexing.
type PostSearchDocument struct {
	PostID  int64
	TopicID int64
	ForumID int64
	Title   string
	Body    string
}

// PostSearchSource is a non-deleted post used to rebuild the search index.
type PostSearchSource struct {
	PostID  int64
	TopicID int64
	ForumID int64
	Title   string
	BodyMD  string
}

// PostSearchFilter narrows full-text post search. ForumIDs must list the
// forums visible to the viewer; an empty list produces no results.
// AuthorUserID optionally restricts results to one author. Sort is either
// "relevance" or "recent".
type PostSearchFilter struct {
	Query        string
	ForumIDs     []int64
	AuthorUserID string
	Sort         string
	Limit        int64
	Offset       int64
}

// PostSearchResult is one matching post with its topic, forum, and category
// display context plus the stored Markdown body for excerpt rendering.
type PostSearchResult struct {
	PostID        int64
	TopicID       int64
	ForumID       int64
	AuthorUserID  string
	PostNumber    int64
	CreatedAt     time.Time
	BodyMD        string
	TopicTitle    string
	TopicSlug     string
	ForumTitle    string
	ForumSlug     string
	CategoryID    int64
	CategoryTitle string
	CategorySlug  string
	Rank          float64
}

// Attachment is an uploaded post attachment. PostID is nil for pending uploads.
type Attachment struct {
	ID             int64
	UploaderUserID string
	PostID         *int64
	OriginalName   string
	StorageKey     string
	MIMEType       string
	SizeBytes      int64
	Width          *int64
	Height         *int64
	ChecksumSHA256 string
	CreatedAt      time.Time
	DeletedAt      *time.Time
}

// UserSettings holds per-user forum preferences.
type UserSettings struct {
	UserID           string
	Timezone         string
	Theme            string
	PostsPerPage     *int64
	AutoSubscribeOwn bool
	NotifyReply      bool
	NotifyQuote      bool
	NotifyMention    bool
	NotifyPM         bool
	UpdatedAt        time.Time
}

// Category is a top-level group of forums on the board index.
type Category struct {
	ID          int64
	Title       string
	Slug        string
	Description string
	Position    int64
	// IsVisible is inserted as given by CreateCategory; false creates a hidden
	// category. Services default new categories to visible.
	IsVisible bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Forum is a container of topics within a category.
type Forum struct {
	ID               int64
	CategoryID       int64
	ParentForumID    *int64
	Title            string
	Slug             string
	Description      string
	Position         int64
	IsArchived       bool
	TopicCount       int64
	PostCount        int64
	LastTopicID      *int64
	LastPostID       *int64
	LastPostAt       *time.Time
	LastPosterUserID *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ForumPermission grants a permission on a forum to a group.
type ForumPermission struct {
	ForumID    int64
	GroupID    int64
	Permission string
}

// Topic is a thread within a forum.
type Topic struct {
	ID                int64
	ForumID           int64
	AuthorUserID      string
	Title             string
	Slug              string
	IsPinned          bool
	PinnedAt          *time.Time
	IsLocked          bool
	LockedAt          *time.Time
	MergedIntoTopicID *int64
	MovedFromForumID  *int64
	ReplyCount        int64
	ViewCount         int64
	NextPostNumber    int64
	LastPostID        *int64
	LastPostAt        *time.Time
	LastPosterUserID  *string
	DeletedAt         *time.Time
	DeletedBy         *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Post is a message inside a topic.
type Post struct {
	ID            int64
	TopicID       int64
	ForumID       int64
	AuthorUserID  string
	PostNumber    int64
	BodyMD        string
	BodyHTML      string
	ReplyToPostID *int64
	EditedAt      *time.Time
	EditCount     int64
	DeletedAt     *time.Time
	DeletedBy     *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ForumPostRecord updates forum counters and last-post pointers after a
// topic or reply post is created. NewTopic increments topic_count.
type ForumPostRecord struct {
	ForumID      int64
	TopicID      int64
	PostID       int64
	PostAt       time.Time
	PosterUserID string
	NewTopic     bool
	UpdatedAt    time.Time
}

// Notification kinds and subscription modes stored in forum tables.
const (
	NotifyModeInApp          = "in_app"
	NotificationKindReply    = "reply"
	NotificationKindQuote    = "quote"
	NotificationKindMention  = "mention"
	NotificationKindPM       = "pm"
	NotificationKindModerate = "moderation"
)

// UserRef is a minimal auth-owned user identity used for mention resolution.
type UserRef struct {
	ID       string
	Username string
}

// TopicSubscription records a user's subscription to a topic.
type TopicSubscription struct {
	UserID     string
	TopicID    int64
	NotifyMode string
	CreatedAt  time.Time
}

// ForumSubscription records a user's subscription to a forum.
type ForumSubscription struct {
	UserID    string
	ForumID   int64
	CreatedAt time.Time
}

// Bookmark records a user's saved topic.
type Bookmark struct {
	UserID    string
	TopicID   int64
	CreatedAt time.Time
}

// Notification is an in-app notification for one user. Payload is a JSON
// object string with event-specific metadata.
type Notification struct {
	ID             int64
	UserID         string
	Kind           string
	ActorUserID    *string
	TopicID        *int64
	PostID         *int64
	ConversationID *int64
	Payload        string
	ReadAt         *time.Time
	CreatedAt      time.Time
}

// NotificationScope carries the authenticated recipient's ID and admin status.
type NotificationScope struct {
	UserID  string
	IsAdmin bool
}

// NotificationContext is a visible notification with the details needed to
// present its current target. Target IDs are zero when they do not apply.
type NotificationContext struct {
	Notification
	ActorUsername      string
	TargetTopicID      int64
	TargetTopicTitle   string
	TargetTopicSlug    string
	TargetTopicDeleted bool
	TargetForumTitle   string
	TargetPostID       int64
	TargetPostDeleted  bool
}

// PMConversation is one private-message conversation.
type PMConversation struct {
	ID              int64
	Subject         string
	CreatedByUserID string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	LastMessageAt   time.Time
}

// PMMailboxEntry contains the conversation and the summary of its latest message.
type PMMailboxEntry struct {
	PMConversation
	LastSenderID string
	LastBodyMD   string
	LastDeleted  bool
	UnreadCount  int64
}

// PMMailboxPage includes counts across the requested mailbox.
type PMMailboxPage struct {
	Conversations []PMMailboxEntry
	Total         int64
	UnreadCount   int64
}

// PMParticipant links a user to a private-message conversation.
type PMParticipant struct {
	ConversationID    int64
	UserID            string
	JoinedAt          time.Time
	LastReadAt        *time.Time
	LastReadMessageID *int64
	LeftAt            *time.Time
}

// PMMessage is one message in a private-message conversation.
type PMMessage struct {
	ID             int64
	ConversationID int64
	SenderUserID   string
	BodyMD         string
	BodyHTML       string
	DeletedAt      *time.Time
	CreatedAt      time.Time
}

// TopicRead is a user's last-read mark for one topic.
type TopicRead struct {
	UserID             string
	TopicID            int64
	LastReadPostID     *int64
	LastReadPostNumber *int64
	LastReadAt         time.Time
	UpdatedAt          time.Time
}

// ForumRead is the point in time through which a user has marked a forum read.
type ForumRead struct {
	UserID     string
	ForumID    int64
	LastReadAt time.Time
	UpdatedAt  time.Time
}

// PostRevision is a snapshot of a post body taken before an edit.
type PostRevision struct {
	ID           int64
	PostID       int64
	EditorUserID string
	BodyMD       string
	Title        *string
	EditReason   string
	CreatedAt    time.Time
}

// VisiblePostRef identifies a visible post during derived counter and
// last-post pointer recomputation.
type VisiblePostRef struct {
	ID           int64
	TopicID      int64
	AuthorUserID string
	CreatedAt    time.Time
}

// TopicAuthorPostCount is one author's non-deleted post count in a topic.
type TopicAuthorPostCount struct {
	AuthorUserID string
	PostCount    int64
}

// Store is the dialect-independent persistence interface. WithTx runs fn with a
// Store bound to the same transaction; returning an error rolls back.
type Store interface {
	WithTx(ctx context.Context, fn func(tx Store) error) error

	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	ListSettings(ctx context.Context) (map[string]string, error)
	// CreateStarterAuthor inserts the credentialless author for the welcome post.
	CreateStarterAuthor(ctx context.Context, id, username string, at time.Time) error

	EnsureGroup(ctx context.Context, seed GroupSeed) (Group, error)
	GetGroupByID(ctx context.Context, id int64) (Group, error)
	GetGroupBySlug(ctx context.Context, slug string) (Group, error)
	ListGroups(ctx context.Context) ([]Group, error)
	LockGroupByID(ctx context.Context, id int64) (Group, error)
	CreateGroup(ctx context.Context, group Group) (Group, error)
	UpdateGroup(ctx context.Context, group Group) (Group, error)
	DeleteGroup(ctx context.Context, id int64) error
	EnsureGlobalPermission(ctx context.Context, groupID int64, permission string) error
	DeleteGlobalPermissions(ctx context.Context, groupID int64) error
	ListGlobalPermissions(ctx context.Context, groupID int64) ([]string, error)

	EnsureUserGroup(ctx context.Context, userID string, groupID int64) error
	DeleteUserGroup(ctx context.Context, userID string, groupID int64) error
	HasUserGroup(ctx context.Context, userID string, groupID int64) (bool, error)
	ListUserGroups(ctx context.Context, userID string) ([]Group, error)
	ListGroupMembers(ctx context.Context, groupID int64) ([]UserAccount, error)

	// GetUserAccountByID reads an auth-owned user account for membership
	// administration. Unknown IDs (and malformed IDs) return ErrNotFound.
	GetUserAccountByID(ctx context.Context, userID string) (UserAccount, error)
	// GetUserAccountByIdentifier finds a user by username (case-insensitive)
	// or email.
	GetUserAccountByIdentifier(ctx context.Context, identifier string) (UserAccount, error)

	// GetUserAuthState reads the auth-owned role and verification state for a
	// user. Unknown IDs return ErrNotFound.
	GetUserAuthState(ctx context.Context, userID string) (UserAuthState, error)

	// LookupUsernames returns usernames keyed by auth user ID for the requested
	// IDs. Unknown or malformed IDs are omitted from the result.
	LookupUsernames(ctx context.Context, userIDs []string) (map[string]string, error)
	// LookupUserSummaries returns public author details keyed by auth user ID
	// for the requested IDs. Unknown or malformed IDs are omitted.
	LookupUserSummaries(ctx context.Context, userIDs []string) (map[string]UserSummary, error)

	ListRanks(ctx context.Context) ([]Rank, error)
	GetRankByID(ctx context.Context, id int64) (Rank, error)
	LockRankByID(ctx context.Context, id int64) (Rank, error)
	CreateRank(ctx context.Context, rank Rank) (Rank, error)
	UpdateRank(ctx context.Context, rank Rank) (Rank, error)
	DeleteRank(ctx context.Context, id int64) error

	// ListAdminUsersPage returns a page and the total matching a case-insensitive
	// username or email substring, ordered by username then ID.
	ListAdminUsersPage(ctx context.Context, search string, limit, offset int64) ([]AdminUser, int64, error)
	GetAdminUserByID(ctx context.Context, userID string) (AdminUser, error)
	LockAdminUserByID(ctx context.Context, userID string) (AdminUser, error)

	CreateBan(ctx context.Context, ban Ban) (Ban, error)
	GetBanByID(ctx context.Context, id int64) (Ban, error)
	ListBans(ctx context.Context) ([]Ban, error)
	RevokeBan(ctx context.Context, id int64, revokedBy string, at time.Time) (Ban, error)
	// LockBanGate serializes login checks, ban changes, and mutations that can
	// remove the last usable administrator, for the rest of the transaction.
	LockBanGate(ctx context.Context) error
	// HasUsableAdministrator checks for an admin role without an active user
	// or email ban. IP bans apply per connection.
	HasUsableAdministrator(ctx context.Context, now time.Time) (bool, error)
	// LockSettingsGate serializes site settings updates for the rest of the
	// transaction so concurrent edits cannot merge into an invalid configuration.
	LockSettingsGate(ctx context.Context) error
	HasActiveBan(ctx context.Context, check BanCheck, now time.Time) (bool, error)
	HasActiveBanForLogin(ctx context.Context, email, ip string, now time.Time) (bool, error)

	InsertAudit(ctx context.Context, entry AuditEntry) (AuditEntry, error)
	// ListAuditPage returns matching audit entries newest first (pagination via
	// Limit/Offset) and the total count from one consistent read snapshot. The
	// viewer must currently have the administrator role in the database.
	ListAuditPage(ctx context.Context, filter AuditFilter) ([]AuditEntry, int64, error)

	CreateReport(ctx context.Context, report Report) (Report, error)
	GetReportByID(ctx context.Context, id int64) (Report, error)
	LockReportByID(ctx context.Context, id int64) (Report, error)
	// ResolveReport marks an open report resolved or dismissed. It returns
	// ErrNotFound when the report is missing or no longer open.
	ResolveReport(ctx context.Context, id int64, status, resolvedBy string, resolvedAt time.Time) (Report, error)
	// ListReportsPage returns report listings matching filter, newest first
	// (pagination via Limit/Offset), and the total count from one consistent
	// read snapshot.
	ListReportsPage(ctx context.Context, filter ReportFilter) ([]ReportListing, int64, error)

	EnsureUserProfile(ctx context.Context, userID string) (UserProfile, error)
	GetUserProfile(ctx context.Context, userID string) (UserProfile, error)
	UpdateUserProfile(ctx context.Context, profile UserProfile) (UserProfile, error)
	// UpdateUserAvatar replaces a user's avatar storage key and timestamp.
	UpdateUserAvatar(ctx context.Context, userID, avatarKey string, updatedAt time.Time) (UserProfile, error)
	// ListUserProfileIDs returns every user profile ID, ordered by ID, for
	// administrative counter recounts.
	ListUserProfileIDs(ctx context.Context) ([]string, error)
	// GetUserPostCounts computes a user's live post and topic counts for
	// counter reconciliation.
	GetUserPostCounts(ctx context.Context, userID string) (UserPostCounts, error)
	// UpdateUserPostCounts replaces a user's derived post and topic counters
	// without changing last_active_at.
	UpdateUserPostCounts(ctx context.Context, userID string, postCount, topicCount int64, updatedAt time.Time) (UserProfile, error)
	// UserDefaultsInitialized reports whether initial account defaults (profile,
	// settings, and initial Registered group membership) were completed.
	UserDefaultsInitialized(ctx context.Context, userID string) (bool, error)
	// MarkUserDefaultsInitialized records completion of initial account defaults.
	MarkUserDefaultsInitialized(ctx context.Context, userID string) error
	EnsureUserSettings(ctx context.Context, userID string) (UserSettings, error)
	GetUserSettings(ctx context.Context, userID string) (UserSettings, error)
	UpdateUserSettings(ctx context.Context, settings UserSettings) (UserSettings, error)
	// ListRecentTopicsByAuthor returns a user's non-deleted, non-merged topics
	// in the given visible forums, newest first.
	ListRecentTopicsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]RecentTopic, error)
	// ListRecentPostsByAuthor returns a user's non-deleted posts in visible,
	// non-deleted topics in the given forums, newest first.
	ListRecentPostsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]RecentPost, error)

	// UpsertPostSearch inserts or replaces a post's search index row with
	// plain-text title/body content.
	UpsertPostSearch(ctx context.Context, doc PostSearchDocument) error
	// DeletePostSearch removes a post from the search index. Missing rows are
	// ignored.
	DeletePostSearch(ctx context.Context, postID int64) error
	// ClearPostSearch removes every search index row for a rebuild.
	ClearPostSearch(ctx context.Context) error
	// LockPostSearchForRebuild serializes a rebuild against concurrent index
	// writes for the rest of the transaction where the dialect supports it.
	LockPostSearchForRebuild(ctx context.Context) error
	// UpdatePostSearchForumByTopic updates the denormalized forum ID of every
	// indexed post in a topic after a topic move.
	UpdatePostSearchForumByTopic(ctx context.Context, topicID, forumID int64) error
	// UpdatePostSearchTitleByTopic refreshes the indexed title for all posts in a topic.
	UpdatePostSearchTitleByTopic(ctx context.Context, topicID int64, title string) error
	// ListPostSearchSources returns all non-deleted posts with their current
	// topic title and Markdown body for rebuilding the search index.
	ListPostSearchSources(ctx context.Context) ([]PostSearchSource, error)
	// SearchPosts returns one page of visible matches and the total count from
	// one consistent read snapshot. Deleted posts and deleted/merged topics are
	// excluded.
	SearchPosts(ctx context.Context, filter PostSearchFilter) ([]PostSearchResult, int64, error)

	CreateCategory(ctx context.Context, category Category) (Category, error)
	GetCategoryByID(ctx context.Context, id int64) (Category, error)
	GetCategoryBySlug(ctx context.Context, slug string) (Category, error)
	ListCategories(ctx context.Context) ([]Category, error)
	// LockCategoryByID returns the current category while holding its write
	// lock for the rest of the transaction.
	LockCategoryByID(ctx context.Context, id int64) (Category, error)
	UpdateCategory(ctx context.Context, category Category) (Category, error)
	DeleteCategory(ctx context.Context, id int64) error

	CreateForum(ctx context.Context, forum Forum) (Forum, error)
	GetForumByID(ctx context.Context, id int64) (Forum, error)
	GetForumByCategoryAndSlug(ctx context.Context, categoryID int64, slug string) (Forum, error)
	ListForumsByCategory(ctx context.Context, categoryID int64) ([]Forum, error)
	ListForums(ctx context.Context) ([]Forum, error)
	UpdateForum(ctx context.Context, forum Forum) (Forum, error)
	DeleteForum(ctx context.Context, id int64) error
	CountForumsByCategory(ctx context.Context, categoryID int64) (int64, error)
	CountChildForums(ctx context.Context, forumID int64) (int64, error)
	// CountAllTopicsByForum counts topics in a forum including soft-deleted
	// and merged topics, for admin delete guards.
	CountAllTopicsByForum(ctx context.Context, forumID int64) (int64, error)

	EnsureForumPermission(ctx context.Context, forumID, groupID int64, permission string) error
	DeleteForumPermissionsByGroup(ctx context.Context, groupID int64) error
	HasForumPermission(ctx context.Context, forumID, groupID int64, permission string) (bool, error)
	ListForumPermissions(ctx context.Context, forumID int64) ([]ForumPermission, error)
	ListForumPermissionsByGroup(ctx context.Context, groupID int64) ([]ForumPermission, error)

	CreateTopic(ctx context.Context, topic Topic) (Topic, error)
	GetTopicByID(ctx context.Context, id int64) (Topic, error)
	GetTopicBySlug(ctx context.Context, forumID int64, slug string) (Topic, error)
	ListTopicsByForum(ctx context.Context, forumID, limit, offset int64) ([]Topic, error)
	// ListMergeTargets pages live topics matching title in the supplied eligible forums.
	// An empty page has a zero total.
	ListMergeTargets(ctx context.Context, sourceTopicID int64, forumIDs []int64, title string, limit, offset int64) ([]Topic, int64, error)
	// ListAllTopics returns every topic including soft-deleted and merged
	// redirects, ordered by ID, for administrative counter recounts.
	ListAllTopics(ctx context.Context) ([]Topic, error)
	CountTopicsByForum(ctx context.Context, forumID int64) (int64, error)
	// ListTopicsByForumForModeration includes soft-deleted topics (excluding
	// merged redirects) so moderators can see and restore them.
	ListTopicsByForumForModeration(ctx context.Context, forumID, limit, offset int64) ([]Topic, error)
	// CountTopicsByForumForModeration counts live and soft-deleted topics in a
	// forum, excluding merged redirects.
	CountTopicsByForumForModeration(ctx context.Context, forumID int64) (int64, error)

	CreatePost(ctx context.Context, post Post) (Post, error)
	GetPostByID(ctx context.Context, id int64) (Post, error)
	// AllocateTopicPostNumber atomically reserves the next post number for a
	// reply in an unlocked, live topic and increments next_post_number.
	AllocateTopicPostNumber(ctx context.Context, topicID, forumID int64) (int64, error)
	// SetTopicFirstPost records the first post's last-post pointer fields.
	SetTopicFirstPost(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (Topic, error)
	// RecordTopicReply increments reply_count and updates last-post pointers.
	RecordTopicReply(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (Topic, error)
	// RecordForumPost increments forum counters and conditionally advances the
	// forum's last-post pointers to the post with the highest ID.
	RecordForumPost(ctx context.Context, record ForumPostRecord) (Forum, error)
	// IncrementUserPostStats adjusts a user's derived post/topic counters and
	// records activity.
	IncrementUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (UserProfile, error)
	// AdjustUserPostStats adjusts a user's derived post/topic counters without
	// changing last_active_at, for removals caused by other users' actions.
	AdjustUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (UserProfile, error)
	ListPostsByTopic(ctx context.Context, topicID, limit, offset int64) ([]Post, error)
	CountPostsByTopic(ctx context.Context, topicID int64) (int64, error)
	// ListPostsByTopicForModeration includes soft-deleted posts as placeholders.
	ListPostsByTopicForModeration(ctx context.Context, topicID, limit, offset int64) ([]Post, error)
	// CountPostsByTopicForModeration counts all posts in a topic, including
	// soft-deleted placeholders.
	CountPostsByTopicForModeration(ctx context.Context, topicID int64) (int64, error)
	// CountAllPostsBefore counts every post in the topic ordered before the
	// post identified by postNumber and postID, including deleted posts.
	CountAllPostsBefore(ctx context.Context, topicID, postNumber, postID int64) (int64, error)
	// ListAllPostsByTopic returns every post in a topic in post-number order,
	// including soft-deleted posts.
	ListAllPostsByTopic(ctx context.Context, topicID int64) ([]Post, error)
	// GetFirstPostByTopic returns the lowest-numbered post in a topic.
	GetFirstPostByTopic(ctx context.Context, topicID int64) (Post, error)
	// CountVisiblePostsBefore counts non-deleted posts in the topic ordered
	// before the post identified by postNumber and postID.
	CountVisiblePostsBefore(ctx context.Context, topicID, postNumber, postID int64) (int64, error)
	InsertPostRevision(ctx context.Context, revision PostRevision) (PostRevision, error)
	ListPostRevisionsByPost(ctx context.Context, postID int64) ([]PostRevision, error)
	// ListRecentPostRevisionsByPost returns up to limit latest revisions in
	// chronological order (oldest to newest).
	ListRecentPostRevisionsByPost(ctx context.Context, postID, limit int64) ([]PostRevision, error)

	// LockForumByID, LockTopicByID, and LockPostByID return the current row
	// while holding its write lock for the rest of the transaction (a plain
	// read on SQLite, whose single connection serializes transactions).
	LockForumByID(ctx context.Context, id int64) (Forum, error)
	LockTopicByID(ctx context.Context, id int64) (Topic, error)
	LockPostByID(ctx context.Context, id int64) (Post, error)

	// UpdatePostEdit replaces a live post's body and advances edit metadata.
	UpdatePostEdit(ctx context.Context, postID int64, bodyMD, bodyHTML string, editedAt, updatedAt time.Time) (Post, error)
	// SoftDeletePost marks a live post deleted, returning ErrNotFound when it
	// is missing or already deleted.
	SoftDeletePost(ctx context.Context, postID int64, deletedBy string, deletedAt time.Time) (Post, error)
	// SoftDeleteTopic marks a live topic deleted, returning ErrNotFound when it
	// is missing or already deleted.
	SoftDeleteTopic(ctx context.Context, topicID int64, deletedBy string, deletedAt time.Time) (Topic, error)
	// RestorePost clears a soft-deleted post's deletion markers, returning
	// ErrNotFound when it is missing or not deleted.
	RestorePost(ctx context.Context, postID int64, updatedAt time.Time) (Post, error)
	// RestoreTopic clears a soft-deleted topic's deletion markers, returning
	// ErrNotFound when it is missing or not deleted.
	RestoreTopic(ctx context.Context, topicID int64, updatedAt time.Time) (Topic, error)

	// SetTopicPinned updates a topic's pin state and timestamp.
	SetTopicPinned(ctx context.Context, topicID int64, pinned bool, pinnedAt *time.Time, updatedAt time.Time) (Topic, error)
	// SetTopicLocked updates a topic's lock state and timestamp.
	SetTopicLocked(ctx context.Context, topicID int64, locked bool, lockedAt *time.Time, updatedAt time.Time) (Topic, error)
	// MoveTopic relocates a topic to another forum with a possibly new slug
	// and records the origin forum.
	MoveTopic(ctx context.Context, topicID, forumID int64, slug string, movedFromForumID int64, updatedAt time.Time) (Topic, error)
	RenameTopic(ctx context.Context, topicID int64, title, slug string, updatedAt time.Time) (Topic, error)
	// UpdateTopicNextPostNumber replaces a topic's next post number.
	UpdateTopicNextPostNumber(ctx context.Context, topicID, nextPostNumber int64, updatedAt time.Time) (Topic, error)
	// MarkTopicMerged marks a topic as a redirect to another topic and clears
	// its derived post counters/pointers.
	MarkTopicMerged(ctx context.Context, topicID, targetTopicID int64, updatedAt time.Time) (Topic, error)
	// UpdatePostsForumByTopic updates the denormalized forum ID of every post
	// in a topic, including soft-deleted posts.
	UpdatePostsForumByTopic(ctx context.Context, topicID, forumID int64) error
	// UpdatePostPlacement sets a post's topic, forum, and post number.
	UpdatePostPlacement(ctx context.Context, postID, topicID, forumID, postNumber int64) (Post, error)

	// CountTopicReplies counts non-deleted replies (post_number > 1).
	CountTopicReplies(ctx context.Context, topicID int64) (int64, error)
	// GetLastVisiblePostByTopic returns the non-deleted post with the latest
	// creation time (tie-broken by post ID), or ErrNotFound when none remains.
	// Using creation time keeps activity/unread pointers monotonic across merges.
	GetLastVisiblePostByTopic(ctx context.Context, topicID int64) (VisiblePostRef, error)
	// UpdateTopicPostState replaces a topic's derived reply count and last-post
	// pointer fields.
	UpdateTopicPostState(ctx context.Context, topicID, replyCount int64, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (Topic, error)
	// ListTopicPostAuthorCounts groups a topic's non-deleted posts by author.
	ListTopicPostAuthorCounts(ctx context.Context, topicID int64) ([]TopicAuthorPostCount, error)

	// CountVisiblePostsByForum counts non-deleted posts in live, non-merged
	// topics of the forum.
	CountVisiblePostsByForum(ctx context.Context, forumID int64) (int64, error)
	// GetLastVisiblePostByForum returns the latest visible post in the forum
	// ordered by creation time then post ID, or ErrNotFound when none exists.
	GetLastVisiblePostByForum(ctx context.Context, forumID int64) (VisiblePostRef, error)
	// UpdateForumPostState replaces a forum's derived counters and last-post
	// pointer fields.
	UpdateForumPostState(ctx context.Context, forumID, topicCount, postCount int64, lastTopicID, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (Forum, error)

	// UpsertTopicRead records a topic read mark. A newer last_read_at always
	// wins; an equal timestamp keeps the furthest post position and an older
	// timestamp is ignored.
	UpsertTopicRead(ctx context.Context, read TopicRead) error
	GetTopicRead(ctx context.Context, userID string, topicID int64) (TopicRead, error)
	// ListTopicReadsByUserForForum returns a user's topic read marks for all
	// topics currently in the forum.
	ListTopicReadsByUserForForum(ctx context.Context, userID string, forumID int64) ([]TopicRead, error)
	// UpsertForumRead records a forum read mark. Existing marks only move
	// forward in time; an older mark is ignored.
	UpsertForumRead(ctx context.Context, read ForumRead) error
	GetForumRead(ctx context.Context, userID string, forumID int64) (ForumRead, error)
	// ListUnreadForumIDs returns forums containing at least one live,
	// non-merged topic whose activity is newer than the user's effective read
	// mark (the later of the topic read and forum read).
	ListUnreadForumIDs(ctx context.Context, userID string) ([]int64, error)
	// IncrementTopicViewCount atomically increments a live, non-merged topic's
	// view count. It returns ErrNotFound when no such topic exists.
	IncrementTopicViewCount(ctx context.Context, topicID int64) error

	// LookupUserRefsByUsernames resolves usernames case-insensitively to user
	// IDs and canonical usernames, keyed by lowercase username. Unknown names
	// are omitted.
	LookupUserRefsByUsernames(ctx context.Context, usernames []string) (map[string]UserRef, error)

	EnsureTopicSubscription(ctx context.Context, sub TopicSubscription) (TopicSubscription, error)
	GetTopicSubscription(ctx context.Context, userID string, topicID int64) (TopicSubscription, error)
	DeleteTopicSubscription(ctx context.Context, userID string, topicID int64) error
	ListTopicSubscriptionsByUser(ctx context.Context, userID string) ([]TopicSubscription, error)
	ListTopicSubscriberIDs(ctx context.Context, topicID int64) ([]string, error)

	EnsureForumSubscription(ctx context.Context, sub ForumSubscription) (ForumSubscription, error)
	GetForumSubscription(ctx context.Context, userID string, forumID int64) (ForumSubscription, error)
	DeleteForumSubscription(ctx context.Context, userID string, forumID int64) error
	ListForumSubscriptionsByUser(ctx context.Context, userID string) ([]ForumSubscription, error)
	ListForumSubscriberIDs(ctx context.Context, forumID int64) ([]string, error)

	EnsureBookmark(ctx context.Context, bookmark Bookmark) (Bookmark, error)
	GetBookmark(ctx context.Context, userID string, topicID int64) (Bookmark, error)
	DeleteBookmark(ctx context.Context, userID string, topicID int64) error
	ListBookmarksByUser(ctx context.Context, userID string) ([]Bookmark, error)
	ListBookmarkUserIDs(ctx context.Context, topicID int64) ([]string, error)

	CreateNotification(ctx context.Context, notification Notification) (Notification, error)
	GetNotificationByID(ctx context.Context, id int64) (Notification, error)
	// GetNotificationForEvent returns the first notification of kind for one
	// recipient and post, or ErrNotFound. It backs per-event deduplication.
	GetNotificationForEvent(ctx context.Context, userID string, postID int64, kind string) (Notification, error)
	ListNotificationsByUser(ctx context.Context, userID string) ([]Notification, error)
	CountVisibleUnreadNotifications(ctx context.Context, scope NotificationScope) (int64, error)
	CountVisibleNotifications(ctx context.Context, scope NotificationScope) (total, unread int64, err error)
	ListVisibleNotifications(ctx context.Context, scope NotificationScope, limit, offset int64) ([]NotificationContext, error)
	MarkVisibleNotificationRead(ctx context.Context, scope NotificationScope, id int64, at time.Time) error
	MarkAllVisibleNotificationsRead(ctx context.Context, scope NotificationScope, at time.Time) (int64, error)
	// DeleteStaleNotifications removes notifications whose target is unavailable
	// independent of forum or site-wide grants.
	DeleteStaleNotifications(ctx context.Context, userID string) error
	// MarkNotificationRead sets read_at only if currently unread and returns
	// the notification. It returns ErrNotFound when the notification is not
	// owned by userID.
	MarkNotificationRead(ctx context.Context, id int64, userID string, at time.Time) (Notification, error)
	// MarkAllNotificationsRead marks every unread notification for userID read
	// and returns the number of updated rows.
	MarkAllNotificationsRead(ctx context.Context, userID string, at time.Time) (int64, error)
	// DeleteNotification removes one notification owned by userID. It returns
	// ErrNotFound when the row does not exist for that owner.
	DeleteNotification(ctx context.Context, id int64, userID string) error

	CreatePMConversation(ctx context.Context, conversation PMConversation) (PMConversation, error)
	// GetPMConversationForParticipant returns ErrNotFound unless userID is an
	// active participant in the conversation.
	GetPMConversationForParticipant(ctx context.Context, conversationID int64, userID string) (PMConversation, error)
	// ListPMMailbox returns a page of active conversations ordered by latest
	// message activity, optionally limited to conversations the user sent to.
	ListPMMailbox(ctx context.Context, userID string, sentOnly bool, limit, offset int64) (PMMailboxPage, error)
	UpdatePMConversationActivity(ctx context.Context, conversationID int64, at time.Time) (PMConversation, error)
	EnsurePMParticipant(ctx context.Context, participant PMParticipant) (PMParticipant, error)
	GetPMParticipant(ctx context.Context, conversationID int64, userID string) (PMParticipant, error)
	// ListPMParticipants returns active participants ordered by join time.
	ListPMParticipants(ctx context.Context, conversationID int64) ([]PMParticipant, error)
	// ListPMMailboxParticipants returns active participants for the listed
	// conversations in which userID is also active.
	ListPMMailboxParticipants(ctx context.Context, userID string, conversationIDs []int64) ([]PMParticipant, error)
	// MarkPMParticipantRead advances an active participant's read position.
	// A nil messageID covers all messages at the supplied timestamp.
	MarkPMParticipantRead(ctx context.Context, conversationID int64, userID string, at time.Time, messageID *int64) error
	CreatePMMessage(ctx context.Context, message PMMessage) (PMMessage, error)
	// GetPMMessageForParticipant returns ErrNotFound unless userID is an active
	// participant in the message's conversation.
	GetPMMessageForParticipant(ctx context.Context, messageID int64, userID string) (PMMessage, error)
	// ListPMMessagesForParticipant pages from the newest message, including
	// soft-deleted placeholders, and returns each page in chronological order.
	ListPMMessagesForParticipant(ctx context.Context, conversationID int64, userID string, limit, offset int64) ([]PMMessage, int64, error)
	// SoftDeletePMMessage marks a message deleted only when senderUserID matches
	// the sender and the message is still live.
	SoftDeletePMMessage(ctx context.Context, messageID int64, senderUserID string, at time.Time) (PMMessage, error)
	// CountUnreadPMMessages counts live messages from other participants newer
	// than userID's last read mark.
	CountUnreadPMMessages(ctx context.Context, conversationID int64, userID string) (int64, error)

	CreateAttachment(ctx context.Context, attachment Attachment) (Attachment, error)
	GetAttachmentByID(ctx context.Context, id int64) (Attachment, error)
	ListAttachmentsByPost(ctx context.Context, postID int64) ([]Attachment, error)
	CountAttachmentsByPost(ctx context.Context, postID int64) (int64, error)
	// BindAttachmentToPost attaches a pending upload owned by uploaderUserID to
	// postID. It returns ErrNotFound when the attachment is missing, not owned,
	// already bound, or deleted.
	BindAttachmentToPost(ctx context.Context, attachmentID int64, uploaderUserID string, postID int64) (Attachment, error)
	// ListPendingAttachmentsBefore returns unbound uploads created before the cutoff.
	ListPendingAttachmentsBefore(ctx context.Context, createdBefore time.Time, limit int64) ([]Attachment, error)
	// MarkPendingAttachmentRemoved makes an owned upload unbindable while
	// retaining its storage key. Bound or already removed uploads are skipped.
	MarkPendingAttachmentRemoved(ctx context.Context, id int64, uploaderUserID string, removedAt time.Time) (Attachment, error)
	// MarkPublishedAttachmentRemoved hides an attachment belonging to postID,
	// retaining its storage key until the file can be deleted.
	MarkPublishedAttachmentRemoved(ctx context.Context, postID, id int64, removedAt time.Time) (Attachment, error)
	// ListRemovedAttachments returns tombstones in increasing ID order.
	ListRemovedAttachments(ctx context.Context, afterID, limit int64) ([]Attachment, error)
	// PurgeRemovedAttachment removes a tombstone after its file is gone.
	PurgeRemovedAttachment(ctx context.Context, id int64) (bool, error)
	// LockAttachmentStorageKey serializes upload and orphan-file checks for a
	// key. Call it before any other work in a transaction.
	LockAttachmentStorageKey(ctx context.Context, key string) error
	// AttachmentStorageKeyExists reports references of any attachment state.
	AttachmentStorageKeyExists(ctx context.Context, key string) (bool, error)
}
