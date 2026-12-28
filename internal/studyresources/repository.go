package studyresources

import (
	"sort"
	"strings"
	"studsphere/backend/internal/ratings"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

type ResourceFilters struct {
	Search string
	Type   string
	Course string
	Year   string
	// Facets are the multi-value narrowing filters and the sort. They are applied
	// to the admin list too, so the same query shape works in both.
	Facets FacetFilters
	// UploaderID restricts to one uploader's rows. The student's "my uploads"
	// list sets it; nothing public does.
	UploaderID uint
	// SavedBy restricts to resources this user has bookmarked. The student's
	// "saved" list sets it from the session.
	SavedBy uint
	// ApprovalStatus restricts the moderation queue to one status. Set ONLY by the
	// admin queue.
	//
	// It is honoured only when PublishedOnly is false, and that coupling is the
	// point rather than an accident: a pending or rejected row must never be
	// reachable by a public read, and the public list's only defence is
	// is_published. If a future caller passes both, publication wins and the
	// approval filter is dropped — a public list that could be widened into
	// showing unreviewed uploads is the one failure this column invites.
	ApprovalStatus string
	// Status is the admin list's "published" or "draft" filter. Both mean an
	// approved row: a student upload in moderation is neither. Anything else is
	// ignored, and PublishedOnly wins over it as it does over ApprovalStatus.
	Status string
	// PublishedOnly restricts the query to published rows. The public list
	// sets it; the admin list leaves it false so drafts and pending rows stay
	// visible.
	PublishedOnly bool
}

// SavedBookmarkType is the bookmarks.item_type study resources are saved under
// (the frontend's RESOURCE_BOOKMARK_TYPE).
const SavedBookmarkType = "study-resource"

func (r *Repository) buildQuery(filters ResourceFilters) *gorm.DB {
	q := r.db.Model(&StudyResource{})
	if filters.UploaderID > 0 {
		q = q.Where("uploaded_by = ?", filters.UploaderID)
	}
	if filters.SavedBy > 0 {
		q = q.Where("id IN (?)", r.db.Table("bookmarks").Select("item_id").
			Where("user_id = ? AND item_type = ?", filters.SavedBy, SavedBookmarkType))
	}
	if filters.PublishedOnly {
		q = q.Where("is_published = ?", true)
	} else if filters.ApprovalStatus != "" {
		q = q.Where("approval_status = ?", filters.ApprovalStatus)
	} else if filters.Status == "published" || filters.Status == "draft" {
		q = q.Where("approval_status = ? AND is_published = ?", ApprovalApproved, filters.Status == "published")
	}
	if filters.Search != "" {
		lower := "%" + strings.ToLower(filters.Search) + "%"
		// First name only: the list shows "First L.", so a surname must not be probeable.
		q = q.Where("LOWER(title) LIKE ? OR LOWER(description) LIKE ? OR LOWER(course) LIKE ? OR LOWER(subject) LIKE ? OR uploaded_by IN (?)",
			lower, lower, lower, lower,
			r.db.Table("users").Select("id").Where("LOWER(first_name) LIKE ? AND role NOT IN ? AND deleted_at IS NULL", lower, []string{"admin", "super_admin", "superadmin"}))
	}
	if filters.Type != "" {
		// A canonical filter must still match rows stored with a legacy
		// spelling ("Past Questions", "PAST_QUESTIONS"), so filter on every
		// stored spelling that normalizes to the requested type.
		if matches := r.resolveTypeFilter(filters.Type); len(matches) > 1 {
			q = q.Where("resource_type IN ?", matches)
		} else if len(matches) == 1 {
			q = q.Where("resource_type = ?", matches[0])
		} else {
			// Unknown type: preserve the historical exact match.
			q = q.Where("resource_type = ?", filters.Type)
		}
	}
	if filters.Course != "" {
		q = q.Where("LOWER(course) LIKE ?", "%"+strings.ToLower(filters.Course)+"%")
	}
	if filters.Year != "" {
		q = q.Where("year = ?", filters.Year)
	}
	q = applyFacetFilters(q, filters.Facets)
	return q
}

// resolveTypeFilter returns every stored resource_type spelling that
// normalizes to the requested type. It combines the known legacy spellings
// with the distinct values actually present in the table, so a canonical
// filter keeps matching rows written by older endpoints. An empty result
// means the requested type is unknown.
func (r *Repository) resolveTypeFilter(value string) []string {
	canonical, err := NormalizeType(value)
	if err != nil {
		return nil
	}

	matches := MatchingStoredTypes(value)
	seen := make(map[string]bool, len(matches))
	for _, match := range matches {
		seen[match] = true
	}

	var stored []string
	if err := r.db.Model(&StudyResource{}).
		Where("resource_type <> ''").
		Distinct().
		Pluck("resource_type", &stored).Error; err == nil {
		for _, candidate := range stored {
			if seen[candidate] {
				continue
			}
			if got, err := NormalizeType(candidate); err == nil && got == canonical {
				seen[candidate] = true
				matches = append(matches, candidate)
			}
		}
	}

	sort.Strings(matches)
	return matches
}

func (r *Repository) FindAll(filters ResourceFilters, page, limit int) ([]StudyResource, int64, error) {
	var total int64
	if err := r.buildQuery(filters).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var resources []StudyResource
	offset := (page - 1) * limit
	err := r.buildQuery(filters).
		Order(facetOrder(filters.Facets.Sort)).
		Offset(offset).
		Limit(limit).
		Find(&resources).Error
	if err == nil {
		r.fillUploaderNames(resources)
	}
	return resources, total, err
}

// fillUploaderNames sets "First L." on each row from one users query. A row with
// no resolvable uploader (admin-seeded, a removed account, or a platform admin's
// upload) is left blank and the client shows the site name.
func (r *Repository) fillUploaderNames(resources []StudyResource) {
	ids := make([]uint, 0, len(resources))
	for _, res := range resources {
		if res.UploadedBy != 0 {
			ids = append(ids, res.UploadedBy)
		}
	}
	if len(ids) == 0 {
		return
	}
	var users []struct {
		ID        uint
		FirstName string
		LastName  string
		Role      string
	}
	if err := r.db.Table("users").Select("id, first_name, last_name, role").
		Where("id IN ? AND deleted_at IS NULL", ids).Scan(&users).Error; err != nil {
		return
	}
	names := make(map[uint]string, len(users))
	for _, u := range users {
		switch u.Role {
		case "admin", "super_admin", "superadmin":
		default:
			names[u.ID] = ratings.DisplayName(u.FirstName, u.LastName)
		}
	}
	for i := range resources {
		resources[i].UploaderName = names[resources[i].UploadedBy]
	}
}

func (r *Repository) FindResourceByID(id uint) (*StudyResource, error) {
	var resource StudyResource
	err := r.db.First(&resource, id).Error
	if err != nil {
		return nil, err
	}
	return &resource, nil
}

func (r *Repository) CreateResource(resource *StudyResource) error {
	// IsPublished carries a `default:true` tag, and GORM never writes a
	// zero-valued field that has a database default. It also reads the default
	// back into the struct after the insert, so the requested value is
	// captured first, the row is fixed up inside the same transaction, and the
	// caller's struct keeps the value it asked for.
	requested := resource.IsPublished
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(resource).Error; err != nil {
			return err
		}
		if !requested {
			if err := tx.Model(&StudyResource{}).
				Where("id = ?", resource.ID).
				UpdateColumn("is_published", false).Error; err != nil {
				return err
			}
		}
		resource.IsPublished = requested
		return nil
	})
}

func (r *Repository) UpdateResource(resource *StudyResource) error {
	return r.db.Save(resource).Error
}

func (r *Repository) DeleteResource(id uint) error {
	return r.db.Delete(&StudyResource{}, id).Error
}

func (r *Repository) IncrementDownloads(id uint) error {
	return r.db.Model(&StudyResource{}).
		Where("id = ?", id).
		UpdateColumn("downloads", gorm.Expr("downloads + 1")).Error
}

func (r *Repository) IncrementViews(id uint) error {
	return r.db.Model(&StudyResource{}).
		Where("id = ?", id).
		UpdateColumn("views", gorm.Expr("views + 1")).Error
}

// DistinctValues returns distinct non-empty values of the given column across
// all non-deleted study resources. column must be a trusted identifier
// ("year" or "course"); it is never user input.
func (r *Repository) DistinctValues(column, order string) ([]string, error) {
	var values []string
	err := r.db.Model(&StudyResource{}).
		Where(column+" <> ''").
		Distinct(column).
		Order(order).
		Pluck(column, &values).Error
	return values, err
}

// DistinctPublishedValues is DistinctValues restricted to published rows. It
// powers the public filter facets so drafts never leak through a facet.
func (r *Repository) DistinctPublishedValues(column, order string) ([]string, error) {
	var values []string
	err := r.db.Model(&StudyResource{}).
		Where("is_published = ?", true).
		Where(column+" <> ''").
		Distinct(column).
		Order(order).
		Pluck(column, &values).Error
	return values, err
}
