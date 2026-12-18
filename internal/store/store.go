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

// UserSummary holds the public author details shown alongside posts.
type UserSummary struct {
	ID            string
	Username      string
	JoinedAt      time.Time
	PostCount     int64
	SignatureMD   string
	SignatureHTML string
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

// Store is the dialect-independent persistence interface. WithTx runs fn with a
// Store bound to the same transaction; returning an error rolls back.
type Store interface {
	WithTx(ctx context.Context, fn func(tx Store) error) error

	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	ListSettings(ctx context.Context) (map[string]string, error)

	EnsureGroup(ctx context.Context, seed GroupSeed) (Group, error)
	GetGroupBySlug(ctx context.Context, slug string) (Group, error)
	ListGroups(ctx context.Context) ([]Group, error)
	EnsureGlobalPermission(ctx context.Context, groupID int64, permission string) error
	ListGlobalPermissions(ctx context.Context, groupID int64) ([]string, error)

	EnsureUserGroup(ctx context.Context, userID string, groupID int64) error
	ListUserGroups(ctx context.Context, userID string) ([]Group, error)

	// LookupUsernames returns usernames keyed by auth user ID for the requested
	// IDs. Unknown or malformed IDs are omitted from the result.
	LookupUsernames(ctx context.Context, userIDs []string) (map[string]string, error)
	// LookupUserSummaries returns public author details keyed by auth user ID
	// for the requested IDs. Unknown or malformed IDs are omitted.
	LookupUserSummaries(ctx context.Context, userIDs []string) (map[string]UserSummary, error)

	InsertAudit(ctx context.Context, entry AuditEntry) (AuditEntry, error)

	EnsureUserProfile(ctx context.Context, userID string) (UserProfile, error)
	GetUserProfile(ctx context.Context, userID string) (UserProfile, error)
	UpdateUserProfile(ctx context.Context, profile UserProfile) (UserProfile, error)
	EnsureUserSettings(ctx context.Context, userID string) (UserSettings, error)
	GetUserSettings(ctx context.Context, userID string) (UserSettings, error)
	UpdateUserSettings(ctx context.Context, settings UserSettings) (UserSettings, error)
	// ListRecentTopicsByAuthor returns a user's non-deleted, non-merged topics
	// in the given visible forums, newest first.
	ListRecentTopicsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]RecentTopic, error)
	// ListRecentPostsByAuthor returns a user's non-deleted posts in visible,
	// non-deleted topics in the given forums, newest first.
	ListRecentPostsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]RecentPost, error)

	CreateCategory(ctx context.Context, category Category) (Category, error)
	GetCategoryByID(ctx context.Context, id int64) (Category, error)
	GetCategoryBySlug(ctx context.Context, slug string) (Category, error)
	ListCategories(ctx context.Context) ([]Category, error)

	CreateForum(ctx context.Context, forum Forum) (Forum, error)
	GetForumByID(ctx context.Context, id int64) (Forum, error)
	GetForumByCategoryAndSlug(ctx context.Context, categoryID int64, slug string) (Forum, error)
	ListForumsByCategory(ctx context.Context, categoryID int64) ([]Forum, error)
	ListForums(ctx context.Context) ([]Forum, error)

	EnsureForumPermission(ctx context.Context, forumID, groupID int64, permission string) error
	HasForumPermission(ctx context.Context, forumID, groupID int64, permission string) (bool, error)
	ListForumPermissions(ctx context.Context, forumID int64) ([]ForumPermission, error)
	ListForumPermissionsByGroup(ctx context.Context, groupID int64) ([]ForumPermission, error)

	CreateTopic(ctx context.Context, topic Topic) (Topic, error)
	GetTopicByID(ctx context.Context, id int64) (Topic, error)
	GetTopicBySlug(ctx context.Context, forumID int64, slug string) (Topic, error)
	ListTopicsByForum(ctx context.Context, forumID, limit, offset int64) ([]Topic, error)
	CountTopicsByForum(ctx context.Context, forumID int64) (int64, error)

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
	// IncrementUserPostStats adjusts a user's derived post/topic counters.
	IncrementUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (UserProfile, error)
	ListPostsByTopic(ctx context.Context, topicID, limit, offset int64) ([]Post, error)
	CountPostsByTopic(ctx context.Context, topicID int64) (int64, error)
	// CountVisiblePostsBefore counts non-deleted posts in the topic ordered
	// before the post identified by postNumber and postID.
	CountVisiblePostsBefore(ctx context.Context, topicID, postNumber, postID int64) (int64, error)
	InsertPostRevision(ctx context.Context, revision PostRevision) (PostRevision, error)
}
