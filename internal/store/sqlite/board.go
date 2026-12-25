package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) EnsureUserProfile(ctx context.Context, userID string) (store.UserProfile, error) {
	now := time.Now().UTC()
	if err := s.q.EnsureUserProfile(ctx, dbgen.EnsureUserProfileParams{
		UserID:    userID,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		return store.UserProfile{}, err
	}
	return s.GetUserProfile(ctx, userID)
}

func (s *Store) GetUserProfile(ctx context.Context, userID string) (store.UserProfile, error) {
	row, err := s.q.GetUserProfile(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) UpdateUserProfile(ctx context.Context, profile store.UserProfile) (store.UserProfile, error) {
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
		UserID:        profile.UserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) UserDefaultsInitialized(ctx context.Context, userID string) (bool, error) {
	value, err := s.q.GetUserDefaultsInitialized(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, store.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return value != 0, nil
}

func (s *Store) MarkUserDefaultsInitialized(ctx context.Context, userID string) error {
	affected, err := s.q.MarkUserDefaultsInitialized(ctx, userID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) EnsureUserSettings(ctx context.Context, userID string) (store.UserSettings, error) {
	if err := s.q.EnsureUserSettings(ctx, dbgen.EnsureUserSettingsParams{
		UserID:    userID,
		UpdatedAt: time.Now().UTC(),
	}); err != nil {
		return store.UserSettings{}, err
	}
	return s.GetUserSettings(ctx, userID)
}

func (s *Store) GetUserSettings(ctx context.Context, userID string) (store.UserSettings, error) {
	row, err := s.q.GetUserSettings(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserSettings{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserSettings{}, err
	}
	return convertUserSettings(row), nil
}

func (s *Store) UpdateUserSettings(ctx context.Context, settings store.UserSettings) (store.UserSettings, error) {
	updatedAt := settings.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserSettings(ctx, dbgen.UpdateUserSettingsParams{
		Timezone:         settings.Timezone,
		Theme:            settings.Theme,
		PostsPerPage:     nullInt64(settings.PostsPerPage),
		AutoSubscribeOwn: boolToInt64(settings.AutoSubscribeOwn),
		NotifyReply:      boolToInt64(settings.NotifyReply),
		NotifyQuote:      boolToInt64(settings.NotifyQuote),
		NotifyMention:    boolToInt64(settings.NotifyMention),
		NotifyPm:         boolToInt64(settings.NotifyPM),
		UpdatedAt:        updatedAt,
		UserID:           settings.UserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
	rows, err := s.q.ListRecentTopicsByAuthor(ctx, dbgen.ListRecentTopicsByAuthorParams{
		AuthorUserID: authorUserID,
		ForumIds:     forumIDs,
		Limit:        limit,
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
	rows, err := s.q.ListRecentPostsByAuthor(ctx, dbgen.ListRecentPostsByAuthorParams{
		AuthorUserID: authorUserID,
		ForumIds:     forumIDs,
		Limit:        limit,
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
		IsVisible:   boolToInt64(category.IsVisible),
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
	if errors.Is(err, sql.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) GetCategoryBySlug(ctx context.Context, slug string) (store.Category, error) {
	row, err := s.q.GetCategoryBySlug(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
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
	if errors.Is(err, sql.ErrNoRows) {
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
		IsVisible:   boolToInt64(category.IsVisible),
		UpdatedAt:   updatedAt,
		ID:          category.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Category{}, store.ErrNotFound
	}
	if err != nil {
		return store.Category{}, err
	}
	return convertCategory(row), nil
}

func (s *Store) DeleteCategory(ctx context.Context, id int64) error {
	_, err := s.q.DeleteCategory(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) CreateForum(ctx context.Context, forum store.Forum) (store.Forum, error) {
	createdAt, updatedAt := ensureTimestamps(forum.CreatedAt, forum.UpdatedAt)
	lastPoster := nullString(forum.LastPosterUserID)
	row, err := s.q.CreateForum(ctx, dbgen.CreateForumParams{
		CategoryID:       forum.CategoryID,
		ParentForumID:    nullInt64(forum.ParentForumID),
		Title:            forum.Title,
		Slug:             forum.Slug,
		Description:      forum.Description,
		Position:         forum.Position,
		IsArchived:       boolToInt64(forum.IsArchived),
		TopicCount:       forum.TopicCount,
		PostCount:        forum.PostCount,
		LastTopicID:      nullInt64(forum.LastTopicID),
		LastPostID:       nullInt64(forum.LastPostID),
		LastPostAt:       nullTime(forum.LastPostAt),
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
	if errors.Is(err, sql.ErrNoRows) {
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
	if errors.Is(err, sql.ErrNoRows) {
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
		ParentForumID: nullInt64(forum.ParentForumID),
		Title:         forum.Title,
		Slug:          forum.Slug,
		Description:   forum.Description,
		Position:      forum.Position,
		IsArchived:    boolToInt64(forum.IsArchived),
		UpdatedAt:     updatedAt,
		ID:            forum.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) DeleteForum(ctx context.Context, id int64) error {
	_, err := s.q.DeleteForum(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) CountForumsByCategory(ctx context.Context, categoryID int64) (int64, error) {
	return s.q.CountForumsByCategory(ctx, categoryID)
}

func (s *Store) CountChildForums(ctx context.Context, forumID int64) (int64, error) {
	return s.q.CountChildForums(ctx, nullInt64(&forumID))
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
	if errors.Is(err, sql.ErrNoRows) {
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
	createdAt, updatedAt := ensureTimestamps(topic.CreatedAt, topic.UpdatedAt)
	if topic.NextPostNumber == 0 {
		topic.NextPostNumber = 2
	}
	lastPoster := nullString(topic.LastPosterUserID)
	deletedBy := nullString(topic.DeletedBy)
	row, err := s.q.CreateTopic(ctx, dbgen.CreateTopicParams{
		ForumID:           topic.ForumID,
		AuthorUserID:      topic.AuthorUserID,
		Title:             topic.Title,
		Slug:              topic.Slug,
		IsPinned:          boolToInt64(topic.IsPinned),
		PinnedAt:          nullTime(topic.PinnedAt),
		IsLocked:          boolToInt64(topic.IsLocked),
		LockedAt:          nullTime(topic.LockedAt),
		MergedIntoTopicID: nullInt64(topic.MergedIntoTopicID),
		MovedFromForumID:  nullInt64(topic.MovedFromForumID),
		ReplyCount:        topic.ReplyCount,
		ViewCount:         topic.ViewCount,
		NextPostNumber:    topic.NextPostNumber,
		LastPostID:        nullInt64(topic.LastPostID),
		LastPostAt:        nullTime(topic.LastPostAt),
		LastPosterUserID:  lastPoster,
		DeletedAt:         nullTime(topic.DeletedAt),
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
	if errors.Is(err, sql.ErrNoRows) {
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
	if errors.Is(err, sql.ErrNoRows) {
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
		ForumID: forumID,
		Limit:   limit,
		Offset:  offset,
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
	createdAt, updatedAt := ensureTimestamps(post.CreatedAt, post.UpdatedAt)
	deletedBy := nullString(post.DeletedBy)
	row, err := s.q.CreatePost(ctx, dbgen.CreatePostParams{
		TopicID:       post.TopicID,
		ForumID:       post.ForumID,
		AuthorUserID:  post.AuthorUserID,
		PostNumber:    post.PostNumber,
		BodyMd:        post.BodyMD,
		BodyHtml:      post.BodyHTML,
		ReplyToPostID: nullInt64(post.ReplyToPostID),
		EditedAt:      nullTime(post.EditedAt),
		EditCount:     post.EditCount,
		DeletedAt:     nullTime(post.DeletedAt),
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
	if errors.Is(err, sql.ErrNoRows) {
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
		TopicID: topicID,
		Limit:   limit,
		Offset:  offset,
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
	if errors.Is(err, sql.ErrNoRows) {
		return 0, store.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return number, nil
}

func (s *Store) SetTopicFirstPost(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (store.Topic, error) {
	postAt = postAt.UTC()
	row, err := s.q.SetTopicFirstPost(ctx, dbgen.SetTopicFirstPostParams{
		PostID:       nullInt64(&postID),
		PostAt:       nullTime(&postAt),
		PosterUserID: nullString(&posterUserID),
		UpdatedAt:    postAt,
		TopicID:      topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RecordTopicReply(ctx context.Context, topicID, postID int64, postAt time.Time, posterUserID string) (store.Topic, error) {
	postAt = postAt.UTC()
	row, err := s.q.RecordTopicReply(ctx, dbgen.RecordTopicReplyParams{
		PostID:       nullInt64(&postID),
		PostAt:       nullTime(&postAt),
		PosterUserID: nullString(&posterUserID),
		UpdatedAt:    postAt,
		TopicID:      topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RecordForumPost(ctx context.Context, record store.ForumPostRecord) (store.Forum, error) {
	postAt := record.PostAt.UTC()
	updatedAt := record.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = postAt
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	var (
		row dbgen.Forum
		err error
	)
	if record.NewTopic {
		row, err = s.q.RecordForumNewTopic(ctx, dbgen.RecordForumNewTopicParams{
			PostID:       nullInt64(&record.PostID),
			TopicID:      nullInt64(&record.TopicID),
			PostAt:       nullTime(&postAt),
			PosterUserID: nullString(&record.PosterUserID),
			UpdatedAt:    updatedAt,
			ForumID:      record.ForumID,
		})
	} else {
		row, err = s.q.RecordForumReply(ctx, dbgen.RecordForumReplyParams{
			PostID:       nullInt64(&record.PostID),
			TopicID:      nullInt64(&record.TopicID),
			PostAt:       nullTime(&postAt),
			PosterUserID: nullString(&record.PosterUserID),
			UpdatedAt:    updatedAt,
			ForumID:      record.ForumID,
		})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) IncrementUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (store.UserProfile, error) {
	at = at.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.IncrementUserPostStats(ctx, dbgen.IncrementUserPostStatsParams{
		PostDelta:    postDelta,
		TopicDelta:   topicDelta,
		LastActiveAt: nullTime(&at),
		UpdatedAt:    at,
		UserID:       userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func (s *Store) AdjustUserPostStats(ctx context.Context, userID string, postDelta, topicDelta int64, at time.Time) (store.UserProfile, error) {
	at = at.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.AdjustUserPostStats(ctx, dbgen.AdjustUserPostStatsParams{
		PostDelta:  postDelta,
		TopicDelta: topicDelta,
		UpdatedAt:  at,
		UserID:     userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		ForumID: forumID,
		Limit:   limit,
		Offset:  offset,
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
		TopicID: topicID,
		Limit:   limit,
		Offset:  offset,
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
	if errors.Is(err, sql.ErrNoRows) {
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
		IsPinned:  boolToInt64(pinned),
		PinnedAt:  nullTime(pinnedAt),
		UpdatedAt: updatedAt,
		ID:        topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		IsLocked:  boolToInt64(locked),
		LockedAt:  nullTime(lockedAt),
		UpdatedAt: updatedAt,
		ID:        topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		MovedFromForumID: nullInt64(&movedFromForumID),
		UpdatedAt:        updatedAt,
		ID:               topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) RenameTopic(ctx context.Context, topicID int64, title, slug string, updatedAt time.Time) (store.Topic, error) {
	row, err := s.q.RenameTopic(ctx, dbgen.RenameTopicParams{
		ID: topicID, Title: title, Slug: slug, UpdatedAt: updatedAt.UTC(),
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		ID:             topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		MergedIntoTopicID: nullInt64(&targetTopicID),
		UpdatedAt:         updatedAt,
		ID:                topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		ID:         postID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		ID:        postID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
		ID:        topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
	createdAt := revision.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.InsertPostRevision(ctx, dbgen.InsertPostRevisionParams{
		PostID:       revision.PostID,
		EditorUserID: revision.EditorUserID,
		BodyMd:       revision.BodyMD,
		Title:        nullString(revision.Title),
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
	if errors.Is(err, sql.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func (s *Store) LockTopicByID(ctx context.Context, id int64) (store.Topic, error) {
	row, err := s.q.LockTopicByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Topic{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, err
	}
	return convertTopic(row), nil
}

func (s *Store) LockPostByID(ctx context.Context, id int64) (store.Post, error) {
	row, err := s.q.LockPostByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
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
		EditedAt:  nullTime(&editedAt),
		UpdatedAt: updatedAt,
		ID:        postID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) SoftDeletePost(ctx context.Context, postID int64, deletedBy string, deletedAt time.Time) (store.Post, error) {
	deletedAt = deletedAt.UTC()
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}
	row, err := s.q.SoftDeletePost(ctx, dbgen.SoftDeletePostParams{
		DeletedAt: nullTime(&deletedAt),
		DeletedBy: nullString(&deletedBy),
		UpdatedAt: deletedAt,
		ID:        postID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	return convertPost(row), nil
}

func (s *Store) SoftDeleteTopic(ctx context.Context, topicID int64, deletedBy string, deletedAt time.Time) (store.Topic, error) {
	deletedAt = deletedAt.UTC()
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	}
	row, err := s.q.SoftDeleteTopic(ctx, dbgen.SoftDeleteTopicParams{
		DeletedAt: nullTime(&deletedAt),
		DeletedBy: nullString(&deletedBy),
		UpdatedAt: deletedAt,
		ID:        topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
	if errors.Is(err, sql.ErrNoRows) {
		return store.VisiblePostRef{}, store.ErrNotFound
	}
	if err != nil {
		return store.VisiblePostRef{}, err
	}
	return store.VisiblePostRef{
		ID:           row.ID,
		AuthorUserID: row.AuthorUserID,
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *Store) UpdateTopicPostState(ctx context.Context, topicID, replyCount int64, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (store.Topic, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateTopicPostState(ctx, dbgen.UpdateTopicPostStateParams{
		ReplyCount:       replyCount,
		LastPostID:       nullInt64(lastPostID),
		LastPostAt:       nullTime(lastPostAt),
		LastPosterUserID: nullString(lastPosterUserID),
		UpdatedAt:        updatedAt,
		ID:               topicID,
	})
	if errors.Is(err, sql.ErrNoRows) {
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
			AuthorUserID: row.AuthorUserID,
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
	if errors.Is(err, sql.ErrNoRows) {
		return store.VisiblePostRef{}, store.ErrNotFound
	}
	if err != nil {
		return store.VisiblePostRef{}, err
	}
	return store.VisiblePostRef{
		ID:           row.ID,
		TopicID:      row.TopicID,
		AuthorUserID: row.AuthorUserID,
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *Store) UpdateForumPostState(ctx context.Context, forumID, topicCount, postCount int64, lastTopicID, lastPostID *int64, lastPostAt *time.Time, lastPosterUserID *string, updatedAt time.Time) (store.Forum, error) {
	updatedAt = updatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateForumPostState(ctx, dbgen.UpdateForumPostStateParams{
		TopicCount:       topicCount,
		PostCount:        postCount,
		LastTopicID:      nullInt64(lastTopicID),
		LastPostID:       nullInt64(lastPostID),
		LastPostAt:       nullTime(lastPostAt),
		LastPosterUserID: nullString(lastPosterUserID),
		UpdatedAt:        updatedAt,
		ID:               forumID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Forum{}, err
	}
	return convertForum(row), nil
}

func convertUserProfile(row dbgen.UserProfile) store.UserProfile {
	return store.UserProfile{
		UserID:          row.UserID,
		AvatarKey:       stringPtr(row.AvatarKey),
		AvatarUpdatedAt: timePtr(row.AvatarUpdatedAt),
		Bio:             row.Bio,
		Location:        row.Location,
		Website:         row.Website,
		SignatureMD:     row.SignatureMd,
		SignatureHTML:   row.SignatureHtml,
		LastActiveAt:    timePtr(row.LastActiveAt),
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
			AuthorUserID:      row.AuthorUserID,
			Title:             row.Title,
			Slug:              row.Slug,
			IsPinned:          row.IsPinned != 0,
			PinnedAt:          timePtr(row.PinnedAt),
			IsLocked:          row.IsLocked != 0,
			LockedAt:          timePtr(row.LockedAt),
			MergedIntoTopicID: int64Ptr(row.MergedIntoTopicID),
			MovedFromForumID:  int64Ptr(row.MovedFromForumID),
			ReplyCount:        row.ReplyCount,
			ViewCount:         row.ViewCount,
			NextPostNumber:    row.NextPostNumber,
			LastPostID:        int64Ptr(row.LastPostID),
			LastPostAt:        timePtr(row.LastPostAt),
			LastPosterUserID:  stringPtr(row.LastPosterUserID),
			DeletedAt:         timePtr(row.DeletedAt),
			DeletedBy:         stringPtr(row.DeletedBy),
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
			AuthorUserID:  row.AuthorUserID,
			PostNumber:    row.PostNumber,
			BodyMD:        row.BodyMd,
			BodyHTML:      row.BodyHtml,
			ReplyToPostID: int64Ptr(row.ReplyToPostID),
			EditedAt:      timePtr(row.EditedAt),
			EditCount:     row.EditCount,
			DeletedAt:     timePtr(row.DeletedAt),
			DeletedBy:     stringPtr(row.DeletedBy),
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
		UserID:           row.UserID,
		Timezone:         row.Timezone,
		Theme:            row.Theme,
		PostsPerPage:     int64Ptr(row.PostsPerPage),
		AutoSubscribeOwn: row.AutoSubscribeOwn != 0,
		NotifyReply:      row.NotifyReply != 0,
		NotifyQuote:      row.NotifyQuote != 0,
		NotifyMention:    row.NotifyMention != 0,
		NotifyPM:         row.NotifyPm != 0,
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
		IsVisible:   row.IsVisible != 0,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func convertForum(row dbgen.Forum) store.Forum {
	return store.Forum{
		ID:               row.ID,
		CategoryID:       row.CategoryID,
		ParentForumID:    int64Ptr(row.ParentForumID),
		Title:            row.Title,
		Slug:             row.Slug,
		Description:      row.Description,
		Position:         row.Position,
		IsArchived:       row.IsArchived != 0,
		TopicCount:       row.TopicCount,
		PostCount:        row.PostCount,
		LastTopicID:      int64Ptr(row.LastTopicID),
		LastPostID:       int64Ptr(row.LastPostID),
		LastPostAt:       timePtr(row.LastPostAt),
		LastPosterUserID: stringPtr(row.LastPosterUserID),
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func convertTopic(row dbgen.Topic) store.Topic {
	return store.Topic{
		ID:                row.ID,
		ForumID:           row.ForumID,
		AuthorUserID:      row.AuthorUserID,
		Title:             row.Title,
		Slug:              row.Slug,
		IsPinned:          row.IsPinned != 0,
		PinnedAt:          timePtr(row.PinnedAt),
		IsLocked:          row.IsLocked != 0,
		LockedAt:          timePtr(row.LockedAt),
		MergedIntoTopicID: int64Ptr(row.MergedIntoTopicID),
		MovedFromForumID:  int64Ptr(row.MovedFromForumID),
		ReplyCount:        row.ReplyCount,
		ViewCount:         row.ViewCount,
		NextPostNumber:    row.NextPostNumber,
		LastPostID:        int64Ptr(row.LastPostID),
		LastPostAt:        timePtr(row.LastPostAt),
		LastPosterUserID:  stringPtr(row.LastPosterUserID),
		DeletedAt:         timePtr(row.DeletedAt),
		DeletedBy:         stringPtr(row.DeletedBy),
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
}

func convertPost(row dbgen.Post) store.Post {
	return store.Post{
		ID:            row.ID,
		TopicID:       row.TopicID,
		ForumID:       row.ForumID,
		AuthorUserID:  row.AuthorUserID,
		PostNumber:    row.PostNumber,
		BodyMD:        row.BodyMd,
		BodyHTML:      row.BodyHtml,
		ReplyToPostID: int64Ptr(row.ReplyToPostID),
		EditedAt:      timePtr(row.EditedAt),
		EditCount:     row.EditCount,
		DeletedAt:     timePtr(row.DeletedAt),
		DeletedBy:     stringPtr(row.DeletedBy),
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}
}

func convertPostRevision(row dbgen.PostRevision) store.PostRevision {
	return store.PostRevision{
		ID:           row.ID,
		PostID:       row.PostID,
		EditorUserID: row.EditorUserID,
		BodyMD:       row.BodyMd,
		Title:        stringPtr(row.Title),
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

func nullString(value *string) sql.NullString {
	return sql.NullString{String: derefString(value), Valid: value != nil}
}

func nullInt64(value *int64) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *value, Valid: true}
}

func nullTime(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *value, Valid: true}
}

func stringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	v := value.String
	return &v
}

func int64Ptr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	v := value.Int64
	return &v
}

func timePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	v := value.Time
	return &v
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
