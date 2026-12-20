package admin

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// Admin audit action names for board structure mutations.
	ActionCategoryCreate  = "admin.category.create"
	ActionCategoryUpdate  = "admin.category.update"
	ActionCategoryDelete  = "admin.category.delete"
	ActionCategoryReorder = "admin.category.reorder"
	ActionForumCreate     = "admin.forum.create"
	ActionForumUpdate     = "admin.forum.update"
	ActionForumDelete     = "admin.forum.delete"
	ActionForumReorder    = "admin.forum.reorder"

	maxBoardTitleRunes       = 100
	maxBoardDescriptionRunes = 1000
	maxBoardSlugLength       = 80
)

var (
	// ErrValidation wraps board structure input validation failures.
	ErrValidation = errors.New("validation failed")
	// ErrCategoryNotEmpty indicates a category still contains forums.
	ErrCategoryNotEmpty = errors.New("category is not empty")
	// ErrForumNotEmpty indicates a forum still contains topics or subforums.
	ErrForumNotEmpty = errors.New("forum is not empty")
	// ErrForumParentInvalid indicates a missing or cross-category parent forum.
	ErrForumParentInvalid = errors.New("invalid parent forum")
	// ErrForumCycle indicates a forum would be nested under itself or a descendant.
	ErrForumCycle = errors.New("forum hierarchy cycle")
	// ErrForumDepth indicates nesting beyond the supported two-level hierarchy.
	ErrForumDepth = errors.New("forum hierarchy too deep")

	errBoardStructureChanged = errors.New("board structure changed")
)

// ValidationError describes a user-facing input error. Settings forms may also
// populate Fields with per-field messages keyed by setting name.
type ValidationError struct {
	Field   string
	Message string
	Fields  map[string]string
}

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return ErrValidation }

// BoardService manages categories and forums for the admin panel.
type BoardService struct {
	Store store.Store
}

// NewBoardService returns a board administration service backed by st.
func NewBoardService(st store.Store) *BoardService {
	return &BoardService{Store: st}
}

// CategoryInput is the editable category form model.
type CategoryInput struct {
	Title       string
	Slug        string
	Description string
	IsVisible   bool
}

// ForumInput is the editable forum form model. IsPrivate only affects default
// permission seeding at creation time and is ignored by updates.
type ForumInput struct {
	CategoryID    int64
	ParentForumID *int64
	Title         string
	Slug          string
	Description   string
	IsArchived    bool
	IsPrivate     bool
}

func (s *BoardService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin board service requires a store")
	}
	return nil
}

// ListCategories returns all categories for administration.
func (s *BoardService) ListCategories(ctx context.Context, viewer *auth.Viewer) ([]store.Category, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	return s.Store.ListCategories(ctx)
}

// GetCategory returns one category for administration.
func (s *BoardService) GetCategory(ctx context.Context, viewer *auth.Viewer, id int64) (store.Category, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Category{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Category{}, err
	}
	return s.Store.GetCategoryByID(ctx, id)
}

// ListForums returns all forums for administration.
func (s *BoardService) ListForums(ctx context.Context, viewer *auth.Viewer) ([]store.Forum, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	return s.Store.ListForums(ctx)
}

// GetForum returns one forum for administration.
func (s *BoardService) GetForum(ctx context.Context, viewer *auth.Viewer, id int64) (store.Forum, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Forum{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Forum{}, err
	}
	return s.Store.GetForumByID(ctx, id)
}

func validateBoardTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", &ValidationError{Field: "title", Message: "Enter a title."}
	}
	if !validBoardText(title) || strings.ContainsAny(title, "\r\n\t") {
		return "", &ValidationError{Field: "title", Message: "Title contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(title) > maxBoardTitleRunes {
		return "", &ValidationError{
			Field:   "title",
			Message: fmt.Sprintf("Title must be at most %d characters.", maxBoardTitleRunes),
		}
	}
	return title, nil
}

func validateBoardDescription(raw string) (string, error) {
	description := strings.TrimSpace(raw)
	if !validBoardText(description) {
		return "", &ValidationError{Field: "description", Message: "Description contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(description) > maxBoardDescriptionRunes {
		return "", &ValidationError{
			Field:   "description",
			Message: fmt.Sprintf("Description must be at most %d characters.", maxBoardDescriptionRunes),
		}
	}
	return description, nil
}

func validBoardText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

func parseBoardSlug(raw, title, fallback string) (string, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return slugifyBoardName(title, fallback), false, nil
	}
	slug := strings.ToLower(raw)
	if len(slug) > maxBoardSlugLength {
		return "", false, &ValidationError{Field: "slug", Message: "Slug must be at most 80 characters."}
	}
	if strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") || strings.Contains(slug, "--") {
		return "", false, &ValidationError{Field: "slug", Message: "Slug must use lowercase letters, numbers, and single hyphens."}
	}
	for i := 0; i < len(slug); i++ {
		c := slug[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return "", false, &ValidationError{Field: "slug", Message: "Slug must use lowercase letters, numbers, and single hyphens."}
		}
	}
	return slug, true, nil
}

func slugifyBoardName(title, fallback string) string {
	title = strings.ToLower(title)
	var out strings.Builder
	lastDash := false
	for _, r := range title {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && out.Len() > 0 {
			out.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(out.String(), "-")
	if len(slug) > maxBoardSlugLength {
		slug = strings.TrimRight(slug[:maxBoardSlugLength], "-")
	}
	if slug == "" {
		slug = fallback
	}
	return slug
}

func slugWithSuffix(base string, suffix int) string {
	if suffix <= 1 {
		return base
	}
	suffixText := "-" + strconv.Itoa(suffix)
	prefix := base
	if len(prefix)+len(suffixText) > maxBoardSlugLength {
		prefix = strings.TrimRight(prefix[:maxBoardSlugLength-len(suffixText)], "-")
	}
	return prefix + suffixText
}

func resolveCategorySlug(ctx context.Context, tx store.Store, rawSlug, title string, excludeID int64) (string, error) {
	slug, explicit, err := parseBoardSlug(rawSlug, title, "category")
	if err != nil {
		return "", err
	}
	check := func(candidate string) (bool, error) {
		existing, err := tx.GetCategoryBySlug(ctx, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return existing.ID != excludeID, nil
	}
	if explicit {
		taken, err := check(slug)
		if err != nil {
			return "", err
		}
		if taken {
			return "", &ValidationError{Field: "slug", Message: "A category with this slug already exists."}
		}
		return slug, nil
	}
	for suffix := 1; suffix <= 1000; suffix++ {
		candidate := slugWithSuffix(slug, suffix)
		taken, err := check(candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", errors.New("could not allocate a unique category slug")
}

func resolveForumSlug(ctx context.Context, tx store.Store, categoryID int64, rawSlug, title string, excludeID int64) (string, error) {
	slug, explicit, err := parseBoardSlug(rawSlug, title, "forum")
	if err != nil {
		return "", err
	}
	check := func(candidate string) (bool, error) {
		existing, err := tx.GetForumByCategoryAndSlug(ctx, categoryID, candidate)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return existing.ID != excludeID, nil
	}
	if explicit {
		taken, err := check(slug)
		if err != nil {
			return "", err
		}
		if taken {
			return "", &ValidationError{Field: "slug", Message: "A forum with this slug already exists in the category."}
		}
		return slug, nil
	}
	for suffix := 1; suffix <= 1000; suffix++ {
		candidate := slugWithSuffix(slug, suffix)
		taken, err := check(candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", errors.New("could not allocate a unique forum slug")
}

func nextCategoryPosition(categories []store.Category) int64 {
	next := int64(0)
	for _, category := range categories {
		if category.Position >= next {
			next = category.Position + 1
		}
	}
	return next
}

func sameParent(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func nextForumPosition(forums []store.Forum, parentID *int64) int64 {
	next := int64(0)
	for _, board := range forums {
		if sameParent(board.ParentForumID, parentID) && board.Position >= next {
			next = board.Position + 1
		}
	}
	return next
}

// CreateCategory validates and inserts a category, then records an audit entry
// in the same transaction.
func (s *BoardService) CreateCategory(ctx context.Context, viewer *auth.Viewer, in CategoryInput) (store.Category, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Category{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Category{}, err
	}
	title, err := validateBoardTitle(in.Title)
	if err != nil {
		return store.Category{}, err
	}
	description, err := validateBoardDescription(in.Description)
	if err != nil {
		return store.Category{}, err
	}
	var created store.Category
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		slug, err := resolveCategorySlug(ctx, tx, in.Slug, title, 0)
		if err != nil {
			return err
		}
		categories, err := tx.ListCategories(ctx)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		created, err = tx.CreateCategory(ctx, store.Category{
			Title:       title,
			Slug:        slug,
			Description: description,
			Position:    nextCategoryPosition(categories),
			IsVisible:   in.IsVisible,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return &ValidationError{Field: "slug", Message: "A category with this slug already exists."}
			}
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionCategoryCreate,
			TargetType: "category",
			TargetID:   strconv.FormatInt(created.ID, 10),
			Metadata: map[string]any{
				"title":      created.Title,
				"slug":       created.Slug,
				"is_visible": created.IsVisible,
				"position":   created.Position,
			},
		})
		return err
	})
	if err != nil {
		return store.Category{}, err
	}
	return created, nil
}

// UpdateCategory updates a category's editable fields and audits the change.
func (s *BoardService) UpdateCategory(ctx context.Context, viewer *auth.Viewer, id int64, in CategoryInput) (store.Category, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Category{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Category{}, err
	}
	title, err := validateBoardTitle(in.Title)
	if err != nil {
		return store.Category{}, err
	}
	description, err := validateBoardDescription(in.Description)
	if err != nil {
		return store.Category{}, err
	}
	var updated store.Category
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockCategoryByID(ctx, id)
		if err != nil {
			return err
		}
		slug, err := resolveCategorySlug(ctx, tx, in.Slug, title, id)
		if err != nil {
			return err
		}
		updated = existing
		updated.Title = title
		updated.Slug = slug
		updated.Description = description
		updated.IsVisible = in.IsVisible
		updated.UpdatedAt = time.Now().UTC()
		updated, err = tx.UpdateCategory(ctx, updated)
		if err != nil {
			if isUniqueViolation(err) {
				return &ValidationError{Field: "slug", Message: "A category with this slug already exists."}
			}
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionCategoryUpdate,
			TargetType: "category",
			TargetID:   strconv.FormatInt(updated.ID, 10),
			Metadata: map[string]any{
				"previous_title":      existing.Title,
				"previous_slug":       existing.Slug,
				"previous_is_visible": existing.IsVisible,
				"title":               updated.Title,
				"slug":                updated.Slug,
				"is_visible":          updated.IsVisible,
			},
		})
		return err
	})
	if err != nil {
		return store.Category{}, err
	}
	return updated, nil
}

// DeleteCategory removes an empty category and audits the deletion.
func (s *BoardService) DeleteCategory(ctx context.Context, viewer *auth.Viewer, id int64) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockCategoryByID(ctx, id)
		if err != nil {
			return err
		}
		count, err := tx.CountForumsByCategory(ctx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrCategoryNotEmpty
		}
		if err := tx.DeleteCategory(ctx, id); err != nil {
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionCategoryDelete,
			TargetType: "category",
			TargetID:   strconv.FormatInt(id, 10),
			Metadata: map[string]any{
				"title": existing.Title,
				"slug":  existing.Slug,
			},
		})
		return err
	})
}

func validateMoveDirection(raw string) (string, error) {
	direction := strings.ToLower(strings.TrimSpace(raw))
	if direction != "up" && direction != "down" {
		return "", &ValidationError{Field: "direction", Message: "Choose up or down."}
	}
	return direction, nil
}

func lockAllCategories(ctx context.Context, tx store.Store) ([]store.Category, error) {
	categories, err := tx.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(categories))
	for _, category := range categories {
		ids = append(ids, category.ID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	locked := make(map[int64]store.Category, len(ids))
	for _, id := range ids {
		category, err := tx.LockCategoryByID(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, errBoardStructureChanged
		}
		if err != nil {
			return nil, err
		}
		locked[id] = category
	}
	latest, err := tx.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	if len(latest) != len(locked) {
		return nil, errBoardStructureChanged
	}
	ordered := make([]store.Category, 0, len(latest))
	for _, category := range latest {
		got, ok := locked[category.ID]
		if !ok {
			return nil, errBoardStructureChanged
		}
		ordered = append(ordered, got)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Position != ordered[j].Position {
			return ordered[i].Position < ordered[j].Position
		}
		return ordered[i].ID < ordered[j].ID
	})
	return ordered, nil
}

// MoveCategory swaps a category with its adjacent sibling and audits the
// reorder when the order changes.
func (s *BoardService) MoveCategory(ctx context.Context, viewer *auth.Viewer, id int64, rawDirection string) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	direction, err := validateMoveDirection(rawDirection)
	if err != nil {
		return err
	}
	var moveErr error
	for attempt := 0; attempt < 5; attempt++ {
		moveErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			categories, err := lockAllCategories(ctx, tx)
			if err != nil {
				return err
			}
			index := -1
			for i, category := range categories {
				if category.ID == id {
					index = i
					break
				}
			}
			if index == -1 {
				return store.ErrNotFound
			}
			target := index - 1
			if direction == "down" {
				target = index + 1
			}
			if target < 0 || target >= len(categories) {
				return nil
			}
			categories[index], categories[target] = categories[target], categories[index]
			now := time.Now().UTC()
			var targetPosition int64
			for i := range categories {
				category := categories[i]
				if category.ID == id {
					targetPosition = int64(i)
				}
				if category.Position == int64(i) {
					continue
				}
				category.Position = int64(i)
				category.UpdatedAt = now
				if _, err := tx.UpdateCategory(ctx, category); err != nil {
					return err
				}
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionCategoryReorder,
				TargetType: "category",
				TargetID:   strconv.FormatInt(id, 10),
				Metadata: map[string]any{
					"direction": direction,
					"position":  targetPosition,
				},
			})
			return err
		})
		if moveErr == nil {
			return nil
		}
		if !errors.Is(moveErr, errBoardStructureChanged) {
			return moveErr
		}
	}
	return moveErr
}

func validateForumParent(ctx context.Context, tx store.Store, forumID, categoryID, parentID int64) (store.Forum, error) {
	if parentID <= 0 {
		return store.Forum{}, ErrForumParentInvalid
	}
	if forumID != 0 && parentID == forumID {
		return store.Forum{}, ErrForumCycle
	}
	// Callers hold the destination category's write lock, so reading the parent
	// and its ancestors without extra row locks is stable and avoids acquiring
	// parent forum locks in a caller-defined order.
	parent, err := tx.GetForumByID(ctx, parentID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Forum{}, ErrForumParentInvalid
	}
	if err != nil {
		return store.Forum{}, err
	}
	if parent.CategoryID != categoryID {
		return store.Forum{}, ErrForumParentInvalid
	}
	if parent.ParentForumID != nil {
		// Walk the chain to distinguish a cycle from a depth violation before
		// enforcing the two-level hierarchy limit.
		cursor := parent
		seen := map[int64]bool{parent.ID: true}
		for cursor.ParentForumID != nil {
			nextID := *cursor.ParentForumID
			if forumID != 0 && nextID == forumID {
				return store.Forum{}, ErrForumCycle
			}
			if seen[nextID] {
				return store.Forum{}, ErrForumParentInvalid
			}
			seen[nextID] = true
			next, err := tx.GetForumByID(ctx, nextID)
			if errors.Is(err, store.ErrNotFound) {
				return store.Forum{}, ErrForumParentInvalid
			}
			if err != nil {
				return store.Forum{}, err
			}
			if forumID != 0 && next.ID == forumID {
				return store.Forum{}, ErrForumCycle
			}
			cursor = next
		}
		return store.Forum{}, ErrForumDepth
	}
	return parent, nil
}

func seedDefaultForumPermissions(ctx context.Context, tx store.Store, forumID int64) error {
	groupSlugs := make([]string, 0, len(seed.DefaultForumPermissions))
	for groupSlug := range seed.DefaultForumPermissions {
		groupSlugs = append(groupSlugs, groupSlug)
	}
	sort.Strings(groupSlugs)
	for _, groupSlug := range groupSlugs {
		group, err := tx.GetGroupBySlug(ctx, groupSlug)
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("seed default forum permissions: group %q not found", groupSlug)
		}
		if err != nil {
			return err
		}
		for _, permission := range seed.DefaultForumPermissions[groupSlug] {
			if err := tx.EnsureForumPermission(ctx, forumID, group.ID, permission); err != nil {
				return err
			}
		}
	}
	return nil
}

// CreateForum validates and inserts a forum, optionally seeding the documented
// public default permissions, then audits the creation in the same transaction.
func (s *BoardService) CreateForum(ctx context.Context, viewer *auth.Viewer, in ForumInput) (store.Forum, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Forum{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Forum{}, err
	}
	if in.CategoryID <= 0 {
		return store.Forum{}, &ValidationError{Field: "category_id", Message: "Choose a category."}
	}
	title, err := validateBoardTitle(in.Title)
	if err != nil {
		return store.Forum{}, err
	}
	description, err := validateBoardDescription(in.Description)
	if err != nil {
		return store.Forum{}, err
	}
	var created store.Forum
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.LockCategoryByID(ctx, in.CategoryID); errors.Is(err, store.ErrNotFound) {
			return &ValidationError{Field: "category_id", Message: "Choose an existing category."}
		} else if err != nil {
			return err
		}
		var parentID *int64
		if in.ParentForumID != nil {
			parent, err := validateForumParent(ctx, tx, 0, in.CategoryID, *in.ParentForumID)
			if err != nil {
				return err
			}
			id := parent.ID
			parentID = &id
		}
		slug, err := resolveForumSlug(ctx, tx, in.CategoryID, in.Slug, title, 0)
		if err != nil {
			return err
		}
		forums, err := tx.ListForumsByCategory(ctx, in.CategoryID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		created, err = tx.CreateForum(ctx, store.Forum{
			CategoryID:    in.CategoryID,
			ParentForumID: parentID,
			Title:         title,
			Slug:          slug,
			Description:   description,
			Position:      nextForumPosition(forums, parentID),
			IsArchived:    in.IsArchived,
			CreatedAt:     now,
			UpdatedAt:     now,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return &ValidationError{Field: "slug", Message: "A forum with this slug already exists in the category."}
			}
			return err
		}
		seeded := false
		if !in.IsPrivate {
			if err := seedDefaultForumPermissions(ctx, tx, created.ID); err != nil {
				return err
			}
			seeded = true
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionForumCreate,
			TargetType: "forum",
			TargetID:   strconv.FormatInt(created.ID, 10),
			ForumID:    &created.ID,
			Metadata: map[string]any{
				"category_id":        created.CategoryID,
				"parent_forum_id":    created.ParentForumID,
				"title":              created.Title,
				"slug":               created.Slug,
				"is_archived":        created.IsArchived,
				"is_private":         in.IsPrivate,
				"permissions_seeded": seeded,
				"position":           created.Position,
			},
		})
		return err
	})
	if err != nil {
		return store.Forum{}, err
	}
	return created, nil
}

// UpdateForum updates a forum's editable fields and audits the change.
func (s *BoardService) UpdateForum(ctx context.Context, viewer *auth.Viewer, id int64, in ForumInput) (store.Forum, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Forum{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Forum{}, err
	}
	if in.CategoryID <= 0 {
		return store.Forum{}, &ValidationError{Field: "category_id", Message: "Choose a category."}
	}
	title, err := validateBoardTitle(in.Title)
	if err != nil {
		return store.Forum{}, err
	}
	description, err := validateBoardDescription(in.Description)
	if err != nil {
		return store.Forum{}, err
	}
	var updated store.Forum
	var updateErr error
	for attempt := 0; attempt < 5; attempt++ {
		updated = store.Forum{}
		updateErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			// Lock order: categories -> forum. Category write locks serialize
			// with posting/edit/delete share locks and prevent FK parent-lock
			// inversion while validating/updating parent relationships.
			initial, err := tx.GetForumByID(ctx, id)
			if err != nil {
				return err
			}
			categoryIDs := []int64{initial.CategoryID}
			if in.CategoryID != initial.CategoryID {
				categoryIDs = append(categoryIDs, in.CategoryID)
			}
			sort.Slice(categoryIDs, func(i, j int) bool { return categoryIDs[i] < categoryIDs[j] })
			var lastCategoryID int64
			for _, categoryID := range categoryIDs {
				if categoryID == lastCategoryID {
					continue
				}
				lastCategoryID = categoryID
				if _, err := tx.LockCategoryByID(ctx, categoryID); errors.Is(err, store.ErrNotFound) {
					if categoryID == in.CategoryID {
						return &ValidationError{Field: "category_id", Message: "Choose an existing category."}
					}
					return store.ErrNotFound
				} else if err != nil {
					return err
				}
			}
			current, err := tx.LockForumByID(ctx, id)
			if err != nil {
				return err
			}
			if current.CategoryID != initial.CategoryID {
				return errBoardStructureChanged
			}
			var parentID *int64
			if in.ParentForumID != nil {
				parent, err := validateForumParent(ctx, tx, id, in.CategoryID, *in.ParentForumID)
				if err != nil {
					return err
				}
				pid := parent.ID
				parentID = &pid
			}
			childCount, err := tx.CountChildForums(ctx, id)
			if err != nil {
				return err
			}
			if in.CategoryID != current.CategoryID && childCount > 0 {
				return &ValidationError{Field: "category_id", Message: "Move or delete this forum's subforums before changing its category."}
			}
			if in.ParentForumID != nil && childCount > 0 && (current.ParentForumID == nil || !sameParent(current.ParentForumID, in.ParentForumID)) {
				return &ValidationError{Field: "parent_forum_id", Message: "A forum with subforums cannot become a subforum."}
			}
			slug, err := resolveForumSlug(ctx, tx, in.CategoryID, in.Slug, title, id)
			if err != nil {
				return err
			}
			forums, err := tx.ListForumsByCategory(ctx, in.CategoryID)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			updated = current
			updated.CategoryID = in.CategoryID
			updated.ParentForumID = parentID
			updated.Title = title
			updated.Slug = slug
			updated.Description = description
			updated.IsArchived = in.IsArchived
			updated.UpdatedAt = now
			if in.CategoryID != current.CategoryID || !sameParent(in.ParentForumID, current.ParentForumID) {
				updated.Position = nextForumPosition(forums, parentID)
			}
			updated, err = tx.UpdateForum(ctx, updated)
			if err != nil {
				if isUniqueViolation(err) {
					return &ValidationError{Field: "slug", Message: "A forum with this slug already exists in the category."}
				}
				return err
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionForumUpdate,
				TargetType: "forum",
				TargetID:   strconv.FormatInt(updated.ID, 10),
				ForumID:    &updated.ID,
				Metadata: map[string]any{
					"previous_category_id":     current.CategoryID,
					"previous_parent_forum_id": current.ParentForumID,
					"previous_title":           current.Title,
					"previous_slug":            current.Slug,
					"previous_is_archived":     current.IsArchived,
					"category_id":              updated.CategoryID,
					"parent_forum_id":          updated.ParentForumID,
					"title":                    updated.Title,
					"slug":                     updated.Slug,
					"is_archived":              updated.IsArchived,
				},
			})
			return err
		})
		if updateErr == nil {
			return updated, nil
		}
		if !errors.Is(updateErr, errBoardStructureChanged) {
			return store.Forum{}, updateErr
		}
	}
	return store.Forum{}, updateErr
}

// DeleteForum removes an empty forum (no topics or subforums) and audits it.
func (s *BoardService) DeleteForum(ctx context.Context, viewer *auth.Viewer, id int64) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	var deleteErr error
	for attempt := 0; attempt < 5; attempt++ {
		deleteErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			initial, err := tx.GetForumByID(ctx, id)
			if err != nil {
				return err
			}
			if _, err := tx.LockCategoryByID(ctx, initial.CategoryID); errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			} else if err != nil {
				return err
			}
			existing, err := tx.LockForumByID(ctx, id)
			if err != nil {
				return err
			}
			if existing.CategoryID != initial.CategoryID {
				return errBoardStructureChanged
			}
			childCount, err := tx.CountChildForums(ctx, id)
			if err != nil {
				return err
			}
			if childCount > 0 {
				return ErrForumNotEmpty
			}
			topicCount, err := tx.CountAllTopicsByForum(ctx, id)
			if err != nil {
				return err
			}
			if topicCount > 0 {
				return ErrForumNotEmpty
			}
			if err := tx.DeleteForum(ctx, id); err != nil {
				return err
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionForumDelete,
				TargetType: "forum",
				TargetID:   strconv.FormatInt(id, 10),
				ForumID:    &id,
				Metadata: map[string]any{
					"category_id":         existing.CategoryID,
					"parent_forum_id":     existing.ParentForumID,
					"title":               existing.Title,
					"slug":                existing.Slug,
					"is_archived":         existing.IsArchived,
					"deleted_topic_count": topicCount,
				},
			})
			return err
		})
		if deleteErr == nil {
			return nil
		}
		if !errors.Is(deleteErr, errBoardStructureChanged) {
			return deleteErr
		}
	}
	return deleteErr
}

// MoveForum swaps a forum with its adjacent sibling (same category and parent)
// and audits the reorder when the order changes.
func (s *BoardService) MoveForum(ctx context.Context, viewer *auth.Viewer, id int64, rawDirection string) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	direction, err := validateMoveDirection(rawDirection)
	if err != nil {
		return err
	}
	var moveErr error
	for attempt := 0; attempt < 5; attempt++ {
		moveErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			initial, err := tx.GetForumByID(ctx, id)
			if err != nil {
				return err
			}
			if _, err := tx.LockCategoryByID(ctx, initial.CategoryID); errors.Is(err, store.ErrNotFound) {
				return errBoardStructureChanged
			} else if err != nil {
				return err
			}
			current, err := tx.LockForumByID(ctx, id)
			if err != nil {
				return err
			}
			if current.CategoryID != initial.CategoryID || !sameParent(current.ParentForumID, initial.ParentForumID) {
				return errBoardStructureChanged
			}
			// The category write lock serializes all forum structure changes in
			// this category, so the sibling set and its positions are stable.
			forums, err := tx.ListForumsByCategory(ctx, current.CategoryID)
			if err != nil {
				return err
			}
			siblings := make([]store.Forum, 0, len(forums))
			for _, board := range forums {
				if sameParent(board.ParentForumID, current.ParentForumID) {
					siblings = append(siblings, board)
				}
			}
			sort.Slice(siblings, func(i, j int) bool {
				if siblings[i].Position != siblings[j].Position {
					return siblings[i].Position < siblings[j].Position
				}
				return siblings[i].ID < siblings[j].ID
			})
			index := -1
			for i, board := range siblings {
				if board.ID == id {
					index = i
					break
				}
			}
			if index == -1 {
				return errBoardStructureChanged
			}
			targetIndex := index - 1
			if direction == "down" {
				targetIndex = index + 1
			}
			if targetIndex < 0 || targetIndex >= len(siblings) {
				return nil
			}
			siblings[index], siblings[targetIndex] = siblings[targetIndex], siblings[index]
			now := time.Now().UTC()
			var targetPosition int64
			for i := range siblings {
				board := siblings[i]
				if board.ID == id {
					targetPosition = int64(i)
				}
				if board.Position == int64(i) {
					continue
				}
				board.Position = int64(i)
				board.UpdatedAt = now
				if _, err := tx.UpdateForum(ctx, board); err != nil {
					return err
				}
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionForumReorder,
				TargetType: "forum",
				TargetID:   strconv.FormatInt(id, 10),
				ForumID:    &id,
				Metadata: map[string]any{
					"direction":   direction,
					"position":    targetPosition,
					"category_id": current.CategoryID,
				},
			})
			return err
		})
		if moveErr == nil {
			return nil
		}
		if !errors.Is(moveErr, errBoardStructureChanged) {
			return moveErr
		}
	}
	return moveErr
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint failed") ||
		strings.Contains(text, "duplicate key value") ||
		strings.Contains(text, "sqlstate 23505")
}
