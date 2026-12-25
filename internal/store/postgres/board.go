package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) EnsureUserProfile(ctx context.Context, userID string) (store.UserProfile, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, err
	}
	now := time.Now().UTC()
	if err := s.q.EnsureUserProfile(ctx, dbgen.EnsureUserProfileParams{
		UserID:    uid,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		return store.UserProfile{}, err
	}
	return s.GetUserProfile(ctx, userID)
}

func (s *Store) GetUserProfile(ctx context.Context, userID string) (store.UserProfile, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, err
	}
	row, err := s.q.GetUserProfile(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) UpdateUserProfile(ctx context.Context, profile store.UserProfile) (store.UserProfile, error) {
	uid, err := uuid.Parse(profile.UserID)
	if err != nil {
		return store.UserProfile{}, err
	}
	updatedAt := profile.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserProfile(ctx, dbgen.UpdateUserProfileParams{
		Bio:           profile.Bio,
		Location:      profile.Location,
		Website:       profile.Website,
		SignatureMd:   profile.SignatureMD,
		SignatureHtml: profile.SignatureHTML,
		UpdatedAt:     updatedAt,
		UserID:        uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) UserDefaultsInitialized(ctx context.Context, userID string) (bool, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return false, store.ErrNotFound
	}
	value, err := s.q.GetUserDefaultsInitialized(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, store.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return value, nil
}

func (s *Store) MarkUserDefaultsInitialized(ctx context.Context, userID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.ErrNotFound
	}
	affected, err := s.q.MarkUserDefaultsInitialized(ctx, uid)
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) EnsureUserSettings(ctx context.Context, userID string) (store.UserSettings, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserSettings{}, err
	}
	if err := s.q.EnsureUserSettings(ctx, dbgen.EnsureUserSettingsParams{
		UserID:    uid,
		UpdatedAt: time.Now().UTC(),
	}); err != nil {
		return store.UserSettings{}, err
	}
	return s.GetUserSettings(ctx, userID)
}

func (s *Store) GetUserSettings(ctx context.Context, userID string) (store.UserSettings, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserSettings{}, err
	}
	row, err := s.q.GetUserSettings(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserSettings{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserSettings{}, err
	}
	return convertUserSettings(row), nil
}

func (s *Store) UpdateUserSettings(ctx context.Context, settings store.UserSettings) (store.UserSettings, error) {
	uid, err := uuid.Parse(settings.UserID)
	if err != nil {
		return store.UserSettings{}, err
	}
	if settings.PostsPerPage != nil && (*settings.PostsPerPage < math.MinInt32 || *settings.PostsPerPage > math.MaxInt32) {
		return store.UserSettings{}, fmt.Errorf("posts_per_page out of range: %d", *settings.PostsPerPage)
	}
	updatedAt := settings.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserSettings(ctx, dbgen.UpdateUserSettingsParams{
		Timezone:         settings.Timezone,
		Theme:            settings.Theme,
		PostsPerPage:     pgInt4(settings.PostsPerPage),
		AutoSubscribeOwn: settings.AutoSubscribeOwn,
		NotifyReply:      settings.NotifyReply,
		NotifyQuote:      settings.NotifyQuote,
		NotifyMention:    settings.NotifyMention,
		NotifyPm:         settings.NotifyPM,
		UpdatedAt:        updatedAt,
		UserID:           uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserSettings{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserSettings{}, err
	}
	return convertUserSettings(row), nil
}

func (s *Store) ListRecentTopicsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]store.RecentTopic, error) {
	if limit < 0 {
		return nil, store.ErrInvalidPagination
	}
	topics := make([]store.RecentTopic, 0)
	if limit == 0 || len(forumIDs) == 0 {
		return topics, nil
	}
	authorID, err := uuid.Parse(authorUserID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRecentTopicsByAuthor(ctx, dbgen.ListRecentTopicsByAuthorParams{
		AuthorUserID: authorID,
		ForumIds:     forumIDs,
		PageLimit:    limit,
	})
	if err != nil {
		return nil, err
	}
	topics = make([]store.RecentTopic, 0, len(rows))
	for _, row := range rows {
		topics = append(topics, convertRecentTopicRow(row))
	}
	return topics, nil
}

func (s *Store) ListRecentPostsByAuthor(ctx context.Context, authorUserID string, forumIDs []int64, limit int64) ([]store.RecentPost, error) {
	if limit < 0 {
		return nil, store.ErrInvalidPagination
	}
	posts := make([]store.RecentPost, 0)
	if limit == 0 || len(forumIDs) == 0 {
		return posts, nil
	}
	authorID, err := uuid.Parse(authorUserID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRecentPostsByAuthor(ctx, dbgen.ListRecentPostsByAuthorParams{
		AuthorUserID: authorID,
		ForumIds:     forumIDs,
		PageLimit:    limit,
	})
	if err != nil {
		return nil, err
	}
	posts = make([]store.RecentPost, 0, len(rows))
	for _, row := range rows {
		posts = append(posts, convertRecentPostRow(row))
	}
	return posts, nil
}

func (s *Store) CreateCategory(ctx context.Context, category store.Category) (store.Category, error) {
	createdAt, updatedAt := ensureTimestamps(category.CreatedAt, category.UpdatedAt)
	row, err := s.q.CreateCategory(ctx, dbgen.CreateCategoryParams{
		Title:       category.Title,
		Slug:        category.Slug,
		Description: category.Description,
		Position:    category.Position,
		IsVisible:   category.IsVisible,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	})
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) GetCategoryByID(ctx context.Context, id int64) (store.Category, error) {
	row, err := s.q.GetCategoryByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) GetCategoryBySlug(ctx context.Context, slug string) (store.Category, error) {
	row, err := s.q.GetCategoryBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) ListCategories(ctx context.Context) ([]store.Category, error) {
	rows, err := s.q.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	categories := make([]store.Category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, convertCategory(row))
	}
	return categories, nil
}

func (s *Store) LockCategoryByID(ctx context.Context, id int64) (store.Category, error) {
	row, err := s.q.LockCategoryByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) UpdateCategory(ctx context.Context, category store.Category) (store.Category, error) {
	updatedAt := category.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateCategory(ctx, dbgen.UpdateCategoryParams{
		Title:       category.Title,
		Slug:        category.Slug,
		Description: category.Description,
		Position:    category.Position,
		IsVisible:   category.IsVisible,
		UpdatedAt:   updatedAt,
		ID:          category.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) DeleteCategory(ctx context.Context, id int64) error {
	_, err := s.q.DeleteCategory(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) CreateForum(ctx context.Context, forum store.Forum) (store.Forum, error) {
	createdAt, updatedAt := ensureTimestamps(forum.CreatedAt, forum.UpdatedAt)
	lastPoster, err := pgUUID(forum.LastPosterUserID)
	if err != nil {
		return store.Forum{}, err
	}
	row, err := s.q.CreateForum(ctx, dbgen.CreateForumParams{
		CategoryID:       forum.CategoryID,
		ParentForumID:    pgInt8(forum.ParentForumID),
		Title:            forum.Title,
		Slug:             forum.Slug,
		Description:      forum.Description,
		Position:         forum.Position,
		IsArchived:       forum.IsArchived,
		TopicCount:       forum.TopicCount,
		PostCount:        forum.PostCount,
		LastTopicID:      pgInt8(forum.LastTopicID),
		LastPostID:       pgInt8(forum.LastPostID),
		LastPostAt:       pgTime(forum.LastPostAt),
		LastPosterUserID: lastPoster,
		CreatedAt:        createdAt,
		UpdatedAt:        updatedAt,
	})
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) GetForumByID(ctx context.Context, id int64) (store.Forum, error) {
	row, err := s.q.GetForumByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) GetForumByCategoryAndSlug(ctx context.Context, categoryID int64, slug string) (store.Forum, error) {
	row, err := s.q.GetForumByCategoryAndSlug(ctx, dbgen.GetForumByCategoryAndSlugParams{
		CategoryID: categoryID,
		Slug:       slug,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) ListForumsByCategory(ctx context.Context, categoryID int64) ([]store.Forum, error) {
	rows, err := s.q.ListForumsByCategory(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	forums := make([]store.Forum, 0, len(rows))
	for _, row := range rows {
		forums = append(forums, convertForum(row))
	}
	return forums, nil
}

func (s *Store) ListForums(ctx context.Context) ([]store.Forum, error) {
	rows, err := s.q.ListForums(ctx)
	if err != nil {
		return nil, err
	}
	forums := make([]store.Forum, 0, len(rows))
	for _, row := range rows {
		forums = append(forums, convertForum(row))
	}
	return forums, nil
}

func (s *Store) UpdateForum(ctx context.Context, forum store.Forum) (store.Forum, error) {
	updatedAt := forum.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateForum(ctx, dbgen.UpdateForumParams{
		CategoryID:    forum.CategoryID,
		ParentForumID: pgInt8(forum.ParentForumID),
		Title:         forum.Title,
		Slug:          forum.Slug,
		Description:   forum.Description,
		Position:      forum.Position,
		IsArchived:    forum.IsArchived,
		UpdatedAt:     updatedAt,
		ID:            forum.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) DeleteForum(ctx context.Context, id int64) error {
	_, err := s.q.DeleteForum(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) CountForumsByCategory(ctx context.Context, categoryID int64) (int64, error) {
	return s.q.CountForumsByCategory(ctx, categoryID)
}

func (s *Store) CountChildForums(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountChildForums(ctx, pgInt8(&forumID))
}

func (s *Store) CountAllTopicsByForum(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountAllTopicsByForum(ctx, forumID)
}

func (s *Store) EnsureForumPermission(ctx context.Context, forumID, groupID int64, permission string) error {
	return s.q.EnsureForumPermission(ctx, dbgen.EnsureForumPermissionParams{
		ForumID:    forumID,
		GroupID:    groupID,
		Permission: permission,
	})
}

func (s *Store) DeleteForumPermissionsByGroup(ctx context.Context, groupID int64) error {
	return s.q.DeleteForumPermissionsByGroup(ctx, groupID)
}

func (s *Store) HasForumPermission(ctx context.Context, forumID, groupID int64, permission string) (bool, error) {
	_, err := s.q.HasForumPermission(ctx, dbgen.HasForumPermissionParams{
		ForumID:    forumID,
		GroupID:    groupID,
		Permission: permission,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) ListForumPermissions(ctx context.Context, forumID int64) ([]store.ForumPermission, error) {
	rows, err := s.q.ListForumPermissions(ctx, forumID)
	if err != nil {
		return nil, err
	}
	permissions := make([]store.ForumPermission, 0, len(rows))
	for _, row := range rows {
		permissions = append(permissions, store.ForumPermission{
			ForumID:    row.ForumID,
			GroupID:    row.GroupID,
			Permission: row.Permission,
		})
	}
	return permissions, nil
}

func (s *Store) ListForumPermissionsByGroup(ctx context.Context, groupID int64) ([]store.ForumPermission, error) {
	rows, err := s.q.ListForumPermissionsByGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	permissions := make([]store.ForumPermission, 0, len(rows))
	for _, row := range rows {
		permissions = append(permissions, store.ForumPermission{
			ForumID:    row.ForumID,
			GroupID:    row.GroupID,
			Permission: row.Permission,
		})
	}
	return permissions, nil
}

func (s *Store) CreateTopic(ctx context.Context, topic store.Topic) (store.Topic, error) {
	authorID, err := uuid.Parse(topic.AuthorUserID)
	if err != nil {
		return store.Topic{}, err
	}
	lastPoster, err := pgUUID(topic.LastPosterUserID)
	if err != nil {
		return store.Topic{}, err
	}
	deletedBy, err := pgUUID(topic.DeletedBy)
	if err != nil {
		return store.Topic{}, err
	}
	createdAt, updatedAt := ensureTimestamps(topic.CreatedAt, topic.UpdatedAt)
	if topic.NextPostNumber == 0 {
		topic.NextPostNumber = 2
	}
	row, err := s.q.CreateTopic(ctx, dbgen.CreateTopicParams{
		ForumID:           topic.ForumID,
		AuthorUserID:      authorID,
		Title:             topic.Title,
		Slug:              topic.Slug,
		IsPinned:          topic.IsPinned,
		PinnedAt:          pgTime(topic.PinnedAt),
		IsLocked:          topic.IsLocked,
		LockedAt:          pgTime(topic.LockedAt),
		MergedIntoTopicID: pgInt8(topic.MergedIntoTopicID),
		MovedFromForumID:  pgInt8(topic.MovedFromForumID),
		ReplyCount:        topic.ReplyCount,
		ViewCount:         topic.ViewCount,
		NextPostNumber:    topic.NextPostNumber,
		LastPostID:        pgInt8(topic.LastPostID),
		LastPostAt:        pgTime(topic.LastPostAt),
		LastPosterUserID:  lastPoster,
		DeletedAt:         pgTime(topic.DeletedAt),
		DeletedBy:         deletedBy,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	})
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) GetTopicByID(ctx context.Context, id int64) (store.Topic, error) {
	row, err := s.q.GetTopicByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) GetTopicBySlug(ctx context.Context, forumID int64, slug string) (store.Topic, error) {
	row, err := s.q.GetTopicBySlug(ctx, dbgen.GetTopicBySlugParams{
		ForumID: forumID,
		Slug:    slug,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) ListTopicsByForum(ctx context.Context, forumID, limit, offset int64) ([]store.Topic, error) {
	if limit < 0 || offset < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListTopicsByForum(ctx, dbgen.ListTopicsByForumParams{
		ForumID:    forumID,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, err
	}
	topics := make([]store.Topic, 0, len(rows))
	for _, row := range rows {
		topics = append(topics, convertTopic(row))
	}
	return topics, nil
}

func (s *Store) CountTopicsByForum(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountTopicsByForum(ctx, forumID)
}

func (s *Store) CreatePost(ctx context.Context, post store.Post) (store.Post, error) {
	authorID, err := uuid.Parse(post.AuthorUserID)
	if err != nil {
		return store.Post{}, err
	}
	deletedBy, err := pgUUID(post.DeletedBy)
	if err != nil {
		return store.Post{}, err
	}
	createdAt, updatedAt := ensureTimestamps(post.CreatedAt, post.UpdatedAt)
	row, err := s.q.CreatePost(ctx, dbgen.CreatePostParams{
		TopicID:       post.TopicID,
		ForumID:       post.ForumID,
		AuthorUserID:  authorID,
		PostNumber:    post.PostNumber,
		BodyMd:        post.BodyMD,
		BodyHtml:      post.BodyHTML,
		ReplyToPostID: pgInt8(post.ReplyToPostID),
		EditedAt:      pgTime(post.EditedAt),
		EditCount:     post.EditCount,
		DeletedAt:     pgTime(post.DeletedAt),
		DeletedBy:     deletedBy,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	})
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) GetPostByID(ctx context.Context, id int64) (store.Post, error) {
	row, err := s.q.GetPostByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) ListPostsByTopic(ctx context.Context, topicID, limit, offset int64) ([]store.Post, error) {
	if limit < 0 || offset < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListPostsByTopic(ctx, dbgen.ListPostsByTopicParams{
		TopicID:    topicID,
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, err
	}
	posts := make([]store.Post, 0, len(rows))
	for _, row := range rows {
		posts = append(posts, convertPost(row))
	}
	return posts, nil
}

func (s *Store) CountPostsByTopic(ctx context.Context, topicID int64) (int64, error) {
	return s.q.CountPostsByTopic(ctx, topicID)
}

func (s *Store) AllocateTopicPostNumber(ctx context.Context, topicID, forumID int64) (int64, error) {
	number, err := s.q.AllocateTopicPostNumber(ctx, dbgen.AllocateTopicPostNumberParams{
		TopicID: topicID,
		ForumID: forumID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return number, nil
}

func (s *Store) SetTopicFirstPost(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (store.Topic, error) {
	posterID, err := uuid.Parse(posterUserID)
	if err != nil {
		return store.Topic{}, err
	}
	postAt = postAt.UTC()
	row, err := s.q.SetTopicFirstPost(ctx, dbgen.SetTopicFirstPostParams{
		PostID:       postID,
		PostAt:       postAt,
		PosterUserID: posterID,
		UpdatedAt:    postAt,
		TopicID:      topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RecordTopicReply(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (store.Topic, error) {
	posterID, err := uuid.Parse(posterUserID)
	if err != nil {
		return store.Topic{}, err
	}
	postAt = postAt.UTC()
	row, err := s.q.RecordTopicReply(ctx, dbgen.RecordTopicReplyParams{
		PostID:       postID,
		PostAt:       postAt,
		PosterUserID: posterID,
		UpdatedAt:    postAt,
		TopicID:      topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RecordForumPost(ctx context.Context, record store.ForumPostRecord) (store.Forum, error) {
	posterID, err := uuid.Parse(record.PosterUserID)
	if err != nil {
		return store.Forum{}, err
	}
	postAt := record.PostAt.UTC()
	updatedAt := record.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = postAt
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	var (
		row  dbgen.Forum
		qerr error
	)
	if record.NewTopic {
		row, qerr = s.q.RecordForumNewTopic(ctx, dbgen.RecordForumNewTopicParams{
			PostID:       record.PostID,
			TopicID:      record.TopicID,
			PostAt:       postAt,
			PosterUserID: posterID,
			UpdatedAt:    updatedAt,
			ForumID:      record.ForumID,
		})
	} else {
		row, qerr = s.q.RecordForumReply(ctx, dbgen.RecordForumReplyParams{
			PostID:       record.PostID,
			TopicID:      record.TopicID,
			PostAt:       postAt,
			PosterUserID: posterID,
			UpdatedAt:    updatedAt,
			ForumID:      record.ForumID,
		})
	}
	if errors.Is(qerr, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if qerr != nil {
		return store.Forum{}, qerr
	}
	return convertForum(row), nil
}

func (s *Store) IncrementUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (store.UserProfile, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, err
	}
	at = at.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.IncrementUserPostStats(ctx, dbgen.IncrementUserPostStatsParams{
		PostDelta:    postDelta,
		TopicDelta:   topicDelta,
		LastActiveAt: at,
		UpdatedAt:    at,
		UserID:       uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) AdjustUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (store.UserProfile, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, err
	}
	at = at.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.AdjustUserPostStats(ctx, dbgen.AdjustUserPostStatsParams{
		PostDelta:  postDelta,
		TopicDelta: topicDelta,
		UpdatedAt:  at,
		UserID:     uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) ListTopicsByForumForModeration(ctx context.Context, forumID, limit, offset int64) ([]store.Topic, error) {
	if limit < 0 || offset < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListTopicsByForumForModeration(ctx, dbgen.ListTopicsByForumForModerationParams{
		ForumID:    forumID,
		PageOffset: offset,
		PageLimit:  limit,
	})
	if err != nil {
		return nil, err
	}
	topics := make([]store.Topic, 0, len(rows))
	for _, row := range rows {
		topics = append(topics, convertTopic(row))
	}
	return topics, nil
}

func (s *Store) CountTopicsByForumForModeration(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountTopicsByForumForModeration(ctx, forumID)
}

func (s *Store) ListPostsByTopicForModeration(ctx context.Context, topicID, limit, offset int64) ([]store.Post, error) {
	if limit < 0 || offset < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListPostsByTopicForModeration(ctx, dbgen.ListPostsByTopicForModerationParams{
		TopicID:    topicID,
		PageOffset: offset,
		PageLimit:  limit,
	})
	if err != nil {
		return nil, err
	}
	posts := make([]store.Post, 0, len(rows))
	for _, row := range rows {
		posts = append(posts, convertPost(row))
	}
	return posts, nil
}

func (s *Store) CountPostsByTopicForModeration(ctx context.Context, topicID int64) (int64, error) {
	return s.q.CountPostsByTopicForModeration(ctx, topicID)
}

func (s *Store) CountAllPostsBefore(ctx context.Context, topicID, postNumber, postID int64) (int64, error) {
	return s.q.CountAllPostsBefore(ctx, dbgen.CountAllPostsBeforeParams{
		TopicID:    topicID,
		PostNumber: postNumber,
		PostID:     postID,
	})
}

func (s *Store) ListAllPostsByTopic(ctx context.Context, topicID int64) ([]store.Post, error) {
	rows, err := s.q.ListAllPostsByTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	posts := make([]store.Post, 0, len(rows))
	for _, row := range rows {
		posts = append(posts, convertPost(row))
	}
	return posts, nil
}

func (s *Store) GetFirstPostByTopic(ctx context.Context, topicID int64) (store.Post, error) {
	row, err := s.q.GetFirstPostByTopic(ctx, topicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) SetTopicPinned(ctx context.Context, topicID int64, pinned bool, pinnedAt *time.Time, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.SetTopicPinned(ctx, dbgen.SetTopicPinnedParams{
		IsPinned:  pinned,
		PinnedAt:  pgTime(pinnedAt),
		UpdatedAt: updatedAt,
		TopicID:   topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) SetTopicLocked(ctx context.Context, topicID int64, locked bool, lockedAt *time.Time, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.SetTopicLocked(ctx, dbgen.SetTopicLockedParams{
		IsLocked:  locked,
		LockedAt:  pgTime(lockedAt),
		UpdatedAt: updatedAt,
		TopicID:   topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) MoveTopic(ctx context.Context, topicID, forumID int64, slug string, movedFromForumID int64, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.MoveTopic(ctx, dbgen.MoveTopicParams{
		ForumID:          forumID,
		Slug:             slug,
		MovedFromForumID: movedFromForumID,
		UpdatedAt:        updatedAt,
		TopicID:          topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RenameTopic(ctx context.Context, topicID int64, title, slug string, updatedAt time.Time) (store.Topic, error) {
	row, err := s.q.RenameTopic(ctx, dbgen.RenameTopicParams{
		TopicID: topicID, Title: title, Slug: slug, UpdatedAt: updatedAt.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) UpdateTopicNextPostNumber(ctx context.Context, topicID, nextPostNumber int64, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateTopicNextPostNumber(ctx, dbgen.UpdateTopicNextPostNumberParams{
		NextPostNumber: nextPostNumber,
		UpdatedAt:      updatedAt,
		TopicID:        topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) MarkTopicMerged(ctx context.Context, topicID, targetTopicID int64, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.MarkTopicMerged(ctx, dbgen.MarkTopicMergedParams{
		MergedIntoTopicID: targetTopicID,
		UpdatedAt:         updatedAt,
		TopicID:           topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) UpdatePostsForumByTopic(ctx context.Context, topicID, forumID int64) error {
	return s.q.UpdatePostsForumByTopic(ctx, dbgen.UpdatePostsForumByTopicParams{
		ForumID: forumID,
		TopicID: topicID,
	})
}

func (s *Store) UpdatePostPlacement(ctx context.Context, postID, topicID, forumID, postNumber int64) (store.Post, error) {
	row, err := s.q.UpdatePostPlacement(ctx, dbgen.UpdatePostPlacementParams{
		TopicID:    topicID,
		ForumID:    forumID,
		PostNumber: postNumber,
		PostID:     postID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) RestorePost(ctx context.Context, postID int64, updatedAt time.Time) (store.Post, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.RestorePost(ctx, dbgen.RestorePostParams{
		UpdatedAt: updatedAt,
		PostID:    postID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) RestoreTopic(ctx context.Context, topicID int64, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.RestoreTopic(ctx, dbgen.RestoreTopicParams{
		UpdatedAt: updatedAt,
		TopicID:   topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) CountVisiblePostsBefore(ctx context.Context, topicID, postNumber, postID int64) (int64, error) {
	return s.q.CountVisiblePostsBefore(ctx, dbgen.CountVisiblePostsBeforeParams{
		TopicID:    topicID,
		PostNumber: postNumber,
		PostID:     postID,
	})
}

func (s *Store) InsertPostRevision(ctx context.Context, revision store.PostRevision) (store.PostRevision, error) {
	editorID, err := uuid.Parse(revision.EditorUserID)
	if err != nil {
		return store.PostRevision{}, err
	}
	createdAt := revision.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.InsertPostRevision(ctx, dbgen.InsertPostRevisionParams{
		PostID:       revision.PostID,
		EditorUserID: editorID,
		BodyMd:       revision.BodyMD,
		Title:        pgText(revision.Title),
		EditReason:   revision.EditReason,
		CreatedAt:    createdAt,
	})
	if err != nil {
		return store.PostRevision{}, err
	}
	return convertPostRevision(row), nil
}

func (s *Store) ListPostRevisionsByPost(ctx context.Context, postID int64) ([]store.PostRevision, error) {
	rows, err := s.q.ListPostRevisionsByPost(ctx, postID)
	if err != nil {
		return nil, err
	}
	revisions := make([]store.PostRevision, 0, len(rows))
	for _, row := range rows {
		revisions = append(revisions, convertPostRevision(row))
	}
	return revisions, nil
}

func (s *Store) ListRecentPostRevisionsByPost(ctx context.Context, postID, limit int64) ([]store.PostRevision, error) {
	if limit < 0 {
		return nil, store.ErrInvalidPagination
	}
	if limit == 0 {
		return []store.PostRevision{}, nil
	}
	rows, err := s.q.ListRecentPostRevisionsByPost(ctx, dbgen.ListRecentPostRevisionsByPostParams{
		PostID:    postID,
		PageLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	revisions := make([]store.PostRevision, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		revisions = append(revisions, convertPostRevision(rows[i]))
	}
	return revisions, nil
}

func (s *Store) LockForumByID(ctx context.Context, id int64) (store.Forum, error) {
	row, err := s.q.LockForumByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) LockTopicByID(ctx context.Context, id int64) (store.Topic, error) {
	row, err := s.q.LockTopicByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) LockPostByID(ctx context.Context, id int64) (store.Post, error) {
	row, err := s.q.LockPostByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) UpdatePostEdit(ctx context.Context, postID int64, bodyMD, bodyHTML string, editedAt, updatedAt time.Time) (store.Post, error) {
	editedAt = editedAt.UTC()
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdatePostEdit(ctx, dbgen.UpdatePostEditParams{
		BodyMd:    bodyMD,
		BodyHtml:  bodyHTML,
		EditedAt:  editedAt,
		UpdatedAt: updatedAt,
		PostID:    postID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) SoftDeletePost(ctx context.Context, postID int64, deletedBy string, deletedAt time.Time) (store.Post, error) {
	actorID, err := uuid.Parse(deletedBy)
	if err != nil {
		return store.Post{}, err
	}
	deletedAt = deletedAt.UTC()
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}
	row, err := s.q.SoftDeletePost(ctx, dbgen.SoftDeletePostParams{
		DeletedAt: deletedAt,
		DeletedBy: actorID,
		UpdatedAt: deletedAt,
		PostID:    postID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) SoftDeleteTopic(ctx context.Context, topicID int64, deletedBy string, deletedAt time.Time) (store.Topic, error) {
	actorID, err := uuid.Parse(deletedBy)
	if err != nil {
		return store.Topic{}, err
	}
	deletedAt = deletedAt.UTC()
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}
	row, err := s.q.SoftDeleteTopic(ctx, dbgen.SoftDeleteTopicParams{
		DeletedAt: deletedAt,
		DeletedBy: actorID,
		UpdatedAt: deletedAt,
		TopicID:   topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) CountTopicReplies(ctx context.Context, topicID int64) (int64, error) {
	return s.q.CountTopicReplies(ctx, topicID)
}

func (s *Store) GetLastVisiblePostByTopic(ctx context.Context, topicID int64) (store.VisiblePostRef, error) {
	row, err := s.q.GetLastVisiblePostByTopic(ctx, topicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.VisiblePostRef{}, store.ErrNotFound
	}
	if err != nil {
		return store.VisiblePostRef{}, err
	}
	return store.VisiblePostRef{
		ID:           row.ID,
		AuthorUserID: row.AuthorUserID.String(),
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *Store) UpdateTopicPostState(ctx context.Context, topicID, replyCount int64, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (store.Topic, error) {
	posterID, err := pgUUID(lastPosterUserID)
	if err != nil {
		return store.Topic{}, err
	}
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateTopicPostState(ctx, dbgen.UpdateTopicPostStateParams{
		ReplyCount:       replyCount,
		LastPostID:       pgInt8(lastPostID),
		LastPostAt:       pgTime(lastPostAt),
		LastPosterUserID: posterID,
		UpdatedAt:        updatedAt,
		TopicID:          topicID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) ListTopicPostAuthorCounts(ctx context.Context, topicID int64) ([]store.TopicAuthorPostCount, error) {
	rows, err := s.q.ListTopicPostAuthorCounts(ctx, topicID)
	if err != nil {
		return nil, err
	}
	counts := make([]store.TopicAuthorPostCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, store.TopicAuthorPostCount{
			AuthorUserID: row.AuthorUserID.String(),
			PostCount:    row.PostCount,
		})
	}
	return counts, nil
}

func (s *Store) CountVisiblePostsByForum(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountVisiblePostsByForum(ctx, forumID)
}

func (s *Store) GetLastVisiblePostByForum(ctx context.Context, forumID int64) (store.VisiblePostRef, error) {
	row, err := s.q.GetLastVisiblePostByForum(ctx, forumID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.VisiblePostRef{}, store.ErrNotFound
	}
	if err != nil {
		return store.VisiblePostRef{}, err
	}
	return store.VisiblePostRef{
		ID:           row.ID,
		TopicID:      row.TopicID,
		AuthorUserID: row.AuthorUserID.String(),
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *Store) UpdateForumPostState(ctx context.Context, forumID, topicCount, postCount int64, lastTopicID, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (store.Forum, error) {
	posterID, err := pgUUID(lastPosterUserID)
	if err != nil {
		return store.Forum{}, err
	}
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateForumPostState(ctx, dbgen.UpdateForumPostStateParams{
		TopicCount:       topicCount,
		PostCount:        postCount,
		LastTopicID:      pgInt8(lastTopicID),
		LastPostID:       pgInt8(lastPostID),
		LastPostAt:       pgTime(lastPostAt),
		LastPosterUserID: posterID,
		UpdatedAt:        updatedAt,
		ForumID:          forumID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func convertUserProfile(row dbgen.UserProfile) store.UserProfile {
	return store.UserProfile{
		UserID:          row.UserID.String(),
		AvatarKey:       pgTextPtr(row.AvatarKey),
		AvatarUpdatedAt: pgTimePtr(row.AvatarUpdatedAt),
		Bio:             row.Bio,
		Location:        row.Location,
		Website:         row.Website,
		SignatureMD:     row.SignatureMd,
		SignatureHTML:   row.SignatureHtml,
		LastActiveAt:    pgTimePtr(row.LastActiveAt),
		PostCount:       row.PostCount,
		TopicCount:      row.TopicCount,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func convertRecentTopicRow(row dbgen.ListRecentTopicsByAuthorRow) store.RecentTopic {
	return store.RecentTopic{
		Topic: store.Topic{
			ID:                row.ID,
			ForumID:           row.ForumID,
			AuthorUserID:      row.AuthorUserID.String(),
			Title:             row.Title,
			Slug:              row.Slug,
			IsPinned:          row.IsPinned,
			PinnedAt:          pgTimePtr(row.PinnedAt),
			IsLocked:          row.IsLocked,
			LockedAt:          pgTimePtr(row.LockedAt),
			MergedIntoTopicID: pgInt8Ptr(row.MergedIntoTopicID),
			MovedFromForumID:  pgInt8Ptr(row.MovedFromForumID),
			ReplyCount:        row.ReplyCount,
			ViewCount:         row.ViewCount,
			NextPostNumber:    row.NextPostNumber,
			LastPostID:        pgInt8Ptr(row.LastPostID),
			LastPostAt:        pgTimePtr(row.LastPostAt),
			LastPosterUserID:  pgUUIDPtr(row.LastPosterUserID),
			DeletedAt:         pgTimePtr(row.DeletedAt),
			DeletedBy:         pgUUIDPtr(row.DeletedBy),
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
		},
		ForumTitle: row.ForumTitle,
		ForumSlug:  row.ForumSlug,
	}
}

func convertRecentPostRow(row dbgen.ListRecentPostsByAuthorRow) store.RecentPost {
	return store.RecentPost{
		Post: store.Post{
			ID:            row.ID,
			TopicID:       row.TopicID,
			ForumID:       row.ForumID,
			AuthorUserID:  row.AuthorUserID.String(),
			PostNumber:    row.PostNumber,
			BodyMD:        row.BodyMd,
			BodyHTML:      row.BodyHtml,
			ReplyToPostID: pgInt8Ptr(row.ReplyToPostID),
			EditedAt:      pgTimePtr(row.EditedAt),
			EditCount:     row.EditCount,
			DeletedAt:     pgTimePtr(row.DeletedAt),
			DeletedBy:     pgUUIDPtr(row.DeletedBy),
			CreatedAt:     row.CreatedAt,
			UpdatedAt:     row.UpdatedAt,
		},
		TopicTitle: row.TopicTitle,
		TopicSlug:  row.TopicSlug,
		ForumTitle: row.ForumTitle,
		ForumSlug:  row.ForumSlug,
	}
}

func convertUserSettings(row dbgen.UserSetting) store.UserSettings {
	return store.UserSettings{
		UserID:           row.UserID.String(),
		Timezone:         row.Timezone,
		Theme:            row.Theme,
		PostsPerPage:     pgInt4Ptr(row.PostsPerPage),
		AutoSubscribeOwn: row.AutoSubscribeOwn,
		NotifyReply:      row.NotifyReply,
		NotifyQuote:      row.NotifyQuote,
		NotifyMention:    row.NotifyMention,
		NotifyPM:         row.NotifyPm,
		UpdatedAt:        row.UpdatedAt,
	}
}

func convertCategory(row dbgen.Category) store.Category {
	return store.Category{
		ID:          row.ID,
		Title:       row.Title,
		Slug:        row.Slug,
		Description: row.Description,
		Position:    row.Position,
		IsVisible:   row.IsVisible,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func convertForum(row dbgen.Forum) store.Forum {
	return store.Forum{
		ID:               row.ID,
		CategoryID:       row.CategoryID,
		ParentForumID:    pgInt8Ptr(row.ParentForumID),
		Title:            row.Title,
		Slug:             row.Slug,
		Description:      row.Description,
		Position:         row.Position,
		IsArchived:       row.IsArchived,
		TopicCount:       row.TopicCount,
		PostCount:        row.PostCount,
		LastTopicID:      pgInt8Ptr(row.LastTopicID),
		LastPostID:       pgInt8Ptr(row.LastPostID),
		LastPostAt:       pgTimePtr(row.LastPostAt),
		LastPosterUserID: pgUUIDPtr(row.LastPosterUserID),
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func convertTopic(row dbgen.Topic) store.Topic {
	return store.Topic{
		ID:                row.ID,
		ForumID:           row.ForumID,
		AuthorUserID:      row.AuthorUserID.String(),
		Title:             row.Title,
		Slug:              row.Slug,
		IsPinned:          row.IsPinned,
		PinnedAt:          pgTimePtr(row.PinnedAt),
		IsLocked:          row.IsLocked,
		LockedAt:          pgTimePtr(row.LockedAt),
		MergedIntoTopicID: pgInt8Ptr(row.MergedIntoTopicID),
		MovedFromForumID:  pgInt8Ptr(row.MovedFromForumID),
		ReplyCount:        row.ReplyCount,
		ViewCount:         row.ViewCount,
		NextPostNumber:    row.NextPostNumber,
		LastPostID:        pgInt8Ptr(row.LastPostID),
		LastPostAt:        pgTimePtr(row.LastPostAt),
		LastPosterUserID:  pgUUIDPtr(row.LastPosterUserID),
		DeletedAt:         pgTimePtr(row.DeletedAt),
		DeletedBy:         pgUUIDPtr(row.DeletedBy),
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
}

func convertPost(row dbgen.Post) store.Post {
	return store.Post{
		ID:            row.ID,
		TopicID:       row.TopicID,
		ForumID:       row.ForumID,
		AuthorUserID:  row.AuthorUserID.String(),
		PostNumber:    row.PostNumber,
		BodyMD:        row.BodyMd,
		BodyHTML:      row.BodyHtml,
		ReplyToPostID: pgInt8Ptr(row.ReplyToPostID),
		EditedAt:      pgTimePtr(row.EditedAt),
		EditCount:     row.EditCount,
		DeletedAt:     pgTimePtr(row.DeletedAt),
		DeletedBy:     pgUUIDPtr(row.DeletedBy),
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}

func convertPostRevision(row dbgen.PostRevision) store.PostRevision {
	return store.PostRevision{
		ID:           row.ID,
		PostID:       row.PostID,
		EditorUserID: row.EditorUserID.String(),
		BodyMD:       row.BodyMd,
		Title:        pgTextPtr(row.Title),
		EditReason:   row.EditReason,
		CreatedAt:    row.CreatedAt,
	}
}

func ensureTimestamps(createdAt, updatedAt time.Time) (time.Time, time.Time) {
	now := time.Now().UTC()
	if createdAt.IsZero() {
		createdAt = now
	}
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	return createdAt, updatedAt
}

func pgText(value *string) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *value, Valid: true}
}

func pgTextPtr(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}

func pgInt8(value *int64) pgtype.Int8 {
	if value == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *value, Valid: true}
}

func pgInt8Ptr(value pgtype.Int8) *int64 {
	if !value.Valid {
		return nil
	}
	v := value.Int64
	return &v
}

func pgInt4(value *int64) pgtype.Int4 {
	if value == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*value), Valid: true}
}

func pgInt4Ptr(value pgtype.Int4) *int64 {
	if !value.Valid {
		return nil
	}
	v := int64(value.Int32)
	return &v
}

func pgTime(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

func pgTimePtr(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time
	return &v
}

func pgUUID(value *string) (pgtype.UUID, error) {
	if value == nil {
		return pgtype.UUID{}, nil
	}
	parsed, err := uuid.Parse(*value)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func pgUUIDPtr(value pgtype.UUID) *string {
	if !value.Valid {
		return nil
	}
	v := uuid.UUID(value.Bytes).String()
	return &v
}
