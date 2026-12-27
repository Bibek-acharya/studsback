package studyresources

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/shared/catalog"
)

// The catalogue facets: how a student narrows a collection by level, faculty,
// subject and so on. Level and Faculty are closed sets because the filter UI
// offers exactly these; everything else is a free label, trimmed and capped.

// Levels, Faculties and Difficulties come from the shared catalogue so study
// resources and mock tests can never disagree about the filter vocabulary.
var (
	Levels       = catalog.Levels
	Faculties    = catalog.Faculties
	Difficulties = catalog.Difficulties
)

var (
	ErrInvalidLevel      = errors.New("level is not one of the supported levels")
	ErrInvalidFaculty    = errors.New("faculty is not one of the supported faculties")
	ErrInvalidDifficulty = errors.New("difficulty must be Easy, Medium or Hard")
	ErrInvalidFacetCount = errors.New("pages and exam minutes cannot be negative")
)

// Facets is the write-side bundle, embedded in the create request so a multipart
// upload carries them as plain form fields.
type Facets struct {
	Level        string `form:"level"`
	Faculty      string `form:"faculty"`
	Subject      string `form:"subject"`
	Board        string `form:"board"`
	Language     string `form:"language"`
	ExamType     string `form:"exam_type"`
	Difficulty   string `form:"difficulty"`
	AcademicYear string `form:"academic_year"`
	Pages        int    `form:"pages"`
	ExamMinutes  int    `form:"exam_minutes"`
}

// FacetsPatch is the update-side bundle: a nil field is left as it was.
type FacetsPatch struct {
	Level        *string `json:"level"`
	Faculty      *string `json:"faculty"`
	Subject      *string `json:"subject"`
	Board        *string `json:"board"`
	Language     *string `json:"language"`
	ExamType     *string `json:"exam_type"`
	Difficulty   *string `json:"difficulty"`
	AcademicYear *string `json:"academic_year"`
	Pages        *int    `json:"pages"`
	ExamMinutes  *int    `json:"exam_minutes"`
}

func oneOf(value string, allowed []string) (string, bool) { return catalog.OneOf(value, allowed) }

func cleanLabel(value string, max int) string { return catalog.CleanLabel(value, max) }

// applyFacets validates and copies the write-side bundle onto a resource.
func applyFacets(resource *StudyResource, in Facets) error {
	level, ok := oneOf(in.Level, Levels)
	if !ok {
		return ErrInvalidLevel
	}
	faculty, ok := oneOf(in.Faculty, Faculties)
	if !ok {
		return ErrInvalidFaculty
	}
	difficulty, ok := oneOf(in.Difficulty, Difficulties)
	if !ok {
		return ErrInvalidDifficulty
	}
	if in.Pages < 0 || in.ExamMinutes < 0 {
		return ErrInvalidFacetCount
	}
	resource.Level, resource.Faculty, resource.Difficulty = level, faculty, difficulty
	resource.Subject = cleanLabel(in.Subject, 120)
	resource.Board = cleanLabel(in.Board, 120)
	resource.Language = cleanLabel(in.Language, 40)
	resource.ExamType = cleanLabel(in.ExamType, 60)
	resource.AcademicYear = cleanLabel(in.AcademicYear, 20)
	resource.Pages, resource.ExamMinutes = in.Pages, in.ExamMinutes
	return nil
}

// patchFacets applies only the fields an update supplied.
func patchFacets(resource *StudyResource, in FacetsPatch) error {
	merged := Facets{
		Level: resource.Level, Faculty: resource.Faculty, Subject: resource.Subject,
		Board: resource.Board, Language: resource.Language, ExamType: resource.ExamType,
		Difficulty: resource.Difficulty, AcademicYear: resource.AcademicYear,
		Pages: resource.Pages, ExamMinutes: resource.ExamMinutes,
	}
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&merged.Level, in.Level)
	set(&merged.Faculty, in.Faculty)
	set(&merged.Subject, in.Subject)
	set(&merged.Board, in.Board)
	set(&merged.Language, in.Language)
	set(&merged.ExamType, in.ExamType)
	set(&merged.Difficulty, in.Difficulty)
	set(&merged.AcademicYear, in.AcademicYear)
	if in.Pages != nil {
		merged.Pages = *in.Pages
	}
	if in.ExamMinutes != nil {
		merged.ExamMinutes = *in.ExamMinutes
	}
	return applyFacets(resource, merged)
}

// ------------------------------------------------------------------ read side

// FacetFilters are the multi-value narrowing filters of the public list. Each
// list is an OR within itself and an AND with the others.
type FacetFilters struct {
	Levels        []string
	Faculties     []string
	Subjects      []string
	Boards        []string
	Languages     []string
	ExamTypes     []string
	Difficulties  []string
	AcademicYears []string
	Years         []string
	FileTypes     []string
	// Durations are bucket names: "under-60", "60-90", "over-90".
	Durations []string
	// WithinDays keeps rows created in the last N days; 0 means any time.
	WithinDays int
	// MinRating keeps rows rated at least this many stars (0 = any).
	MinRating float64
	// Sort is one of the Sort* constants.
	Sort string
}

const (
	SortNewest     = "newest"
	SortPopular    = "popular"
	SortPages      = "pages"
	SortExamYear   = "exam_year"
	SortSubject    = "subject"
	SortShortest   = "shortest"
	SortRecentEdit = "updated"
	SortRating     = "rating"
)

// fileTypeExtensions maps the filter's file-type names to stored extensions.
var fileTypeExtensions = map[string][]string{
	"PDF": {".pdf"},
	"DOC": {".doc", ".docx"},
	"PPT": {".ppt", ".pptx"},
}

func splitList(values []string) []string { return catalog.SplitList(values) }

// FacetFiltersFromQuery reads the facet query parameters.
func FacetFiltersFromQuery(c *gin.Context) FacetFilters {
	list := func(key string) []string { return splitList(c.QueryArray(key)) }
	f := FacetFilters{
		Levels: list("level"), Faculties: list("faculty"), Subjects: list("subject"),
		Boards: list("board"), Languages: list("language"), ExamTypes: list("exam_type"),
		Difficulties: list("difficulty"), AcademicYears: list("academic_year"),
		Years: list("year"), FileTypes: list("ftype"), Durations: list("duration"),
		Sort: c.Query("sort"),
	}
	if v, err := strconv.ParseFloat(c.Query("min_rating"), 64); err == nil && v > 0 && v <= 5 {
		f.MinRating = v
	}
	switch c.Query("date") {
	case "week":
		f.WithinDays = 7
	case "month":
		f.WithinDays = 30
	case "3months":
		f.WithinDays = 90
	case "year":
		f.WithinDays = 365
	}
	return f
}

func lowerAll(values []string) []string { return catalog.Lower(values) }

// applyFacetFilters narrows a query. Matching is case-insensitive equality, so a
// facet value picked from the options always matches the row it came from.
func applyFacetFilters(q *gorm.DB, f FacetFilters) *gorm.DB {
	in := func(column string, values []string) {
		if len(values) > 0 {
			q = q.Where("LOWER("+column+") IN ?", lowerAll(values))
		}
	}
	in("level", f.Levels)
	in("faculty", f.Faculties)
	in("subject", f.Subjects)
	in("board", f.Boards)
	in("language", f.Languages)
	in("exam_type", f.ExamTypes)
	in("difficulty", f.Difficulties)
	in("academic_year", f.AcademicYears)
	if len(f.Years) > 0 {
		q = q.Where("year IN ?", f.Years)
	}
	if len(f.FileTypes) > 0 {
		var clauses []string
		var args []interface{}
		for _, name := range f.FileTypes {
			for _, ext := range fileTypeExtensions[strings.ToUpper(name)] {
				clauses = append(clauses, "LOWER(file_name) LIKE ?")
				args = append(args, "%"+ext)
			}
		}
		if len(clauses) == 0 {
			// An unknown type matches nothing rather than everything.
			q = q.Where("1 = 0")
		} else {
			q = q.Where("("+strings.Join(clauses, " OR ")+")", args...)
		}
	}
	if len(f.Durations) > 0 {
		var clauses []string
		for _, bucket := range f.Durations {
			switch bucket {
			case "under-15":
				clauses = append(clauses, "(duration_seconds > 0 AND duration_seconds < 900)")
			case "15-45":
				clauses = append(clauses, "(duration_seconds BETWEEN 900 AND 2700)")
			case "over-45":
				clauses = append(clauses, "duration_seconds > 2700")
			case "under-60":
				clauses = append(clauses, "(exam_minutes > 0 AND exam_minutes < 60)")
			case "60-90":
				clauses = append(clauses, "(exam_minutes BETWEEN 60 AND 90)")
			case "over-90":
				clauses = append(clauses, "exam_minutes > 90")
			}
		}
		if len(clauses) == 0 {
			q = q.Where("1 = 0")
		} else {
			q = q.Where("(" + strings.Join(clauses, " OR ") + ")")
		}
	}
	if f.MinRating > 0 {
		q = q.Where("rating_avg >= ? AND rating_count > 0", f.MinRating)
	}
	if f.WithinDays > 0 {
		q = q.Where("created_at >= ?", time.Now().AddDate(0, 0, -f.WithinDays))
	}
	return q
}

// facetOrder maps the public sort names to a fixed ORDER BY (never interpolated
// from the client). Every clause ends on id so paging is stable.
func facetOrder(sortName string) string {
	switch sortName {
	case SortPopular:
		return "(downloads + views) DESC, created_at DESC, id DESC"
	case SortRating:
		return "rating_avg DESC, rating_count DESC, created_at DESC, id DESC"
	case SortPages:
		return "pages DESC, created_at DESC, id DESC"
	case SortExamYear:
		return "year DESC, created_at DESC, id DESC"
	case SortSubject:
		return "LOWER(subject) ASC, created_at DESC, id DESC"
	case SortShortest:
		// Model papers carry exam_minutes, video lectures duration_seconds; the
		// shorter of whichever is known sorts first, unknowns last.
		return "CASE WHEN COALESCE(NULLIF(duration_seconds, 0), exam_minutes * 60) > 0 THEN 0 ELSE 1 END, " +
			"COALESCE(NULLIF(duration_seconds, 0), exam_minutes * 60) ASC, created_at DESC, id DESC"
	case SortRecentEdit:
		return "updated_at DESC, id DESC"
	default:
		return "created_at DESC, id DESC"
	}
}

// FacetOption is one selectable value and how many published rows carry it.
type FacetOption struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

var facetColumns = []string{
	"level", "faculty", "subject", "board", "language",
	"exam_type", "difficulty", "academic_year", "year",
}

// FacetOptions counts the options for every facet over the published rows of
// one type ("" for all). Counts ignore the other active filters on purpose: it
// is the catalogue's vocabulary, which stays stable while a student narrows.
// The one exception is Subject, which follows narrow's levels and faculties.
// Level and Faculty keep their teaching order; the rest are by count.
func (r *Repository) FacetOptions(resourceType string, narrow FacetFilters) (map[string][]FacetOption, error) {
	out := make(map[string][]FacetOption, len(facetColumns))
	for _, column := range facetColumns {
		q := r.db.Model(&StudyResource{}).Where("is_published = ?", true).Where(column + " <> ''")
		if resourceType != "" {
			if matches := r.resolveTypeFilter(resourceType); len(matches) > 0 {
				q = q.Where("resource_type IN ?", matches)
			}
		}
		if column == "subject" {
			q = applyFacetFilters(q, FacetFilters{Levels: narrow.Levels, Faculties: narrow.Faculties})
		}
		var rows []FacetOption
		if err := q.Select(column + " AS value, COUNT(*) AS count").Group(column).Scan(&rows).Error; err != nil {
			return nil, err
		}
		switch column {
		case "level":
			sortByOrder(rows, Levels)
		case "faculty":
			sortByOrder(rows, Faculties)
		case "year", "academic_year":
			sort.Slice(rows, func(i, j int) bool { return rows[i].Value > rows[j].Value })
		default:
			sort.Slice(rows, func(i, j int) bool {
				if rows[i].Count != rows[j].Count {
					return rows[i].Count > rows[j].Count
				}
				return rows[i].Value < rows[j].Value
			})
		}
		if rows == nil {
			rows = []FacetOption{}
		}
		out[column] = rows
	}

	base := func() *gorm.DB {
		q := r.db.Model(&StudyResource{}).Where("is_published = ?", true)
		if resourceType != "" {
			if matches := r.resolveTypeFilter(resourceType); len(matches) > 0 {
				q = q.Where("resource_type IN ?", matches)
			}
		}
		return q
	}

	// File types are not a column: they are counted from the file name with the
	// same extension rules the ftype filter applies, so a count and its filter
	// always agree.
	fileTypes := []FacetOption{}
	for _, name := range []string{"PDF", "DOC", "PPT"} {
		var clauses []string
		var args []interface{}
		for _, ext := range fileTypeExtensions[name] {
			clauses = append(clauses, "LOWER(file_name) LIKE ?")
			args = append(args, "%"+ext)
		}
		var n int64
		if len(clauses) > 0 {
			if err := base().Where("("+strings.Join(clauses, " OR ")+")", args...).Count(&n).Error; err != nil {
				return nil, err
			}
		}
		fileTypes = append(fileTypes, FacetOption{Value: name, Count: int(n)})
	}
	out["ftype"] = fileTypes

	// Duration buckets, counted with the same ranges the duration filter uses.
	durations := []FacetOption{}
	for _, b := range []struct{ value, where string }{
		{"under-60", "exam_minutes > 0 AND exam_minutes < 60"},
		{"60-90", "exam_minutes BETWEEN 60 AND 90"},
		{"over-90", "exam_minutes > 90"},
		{"under-15", "duration_seconds > 0 AND duration_seconds < 900"},
		{"15-45", "duration_seconds BETWEEN 900 AND 2700"},
		{"over-45", "duration_seconds > 2700"},
	} {
		var n int64
		if err := base().Where(b.where).Count(&n).Error; err != nil {
			return nil, err
		}
		durations = append(durations, FacetOption{Value: b.value, Count: int(n)})
	}
	out["duration"] = durations
	return out, nil
}

func sortByOrder(rows []FacetOption, order []string) {
	rank := map[string]int{}
	for i, v := range order {
		rank[v] = i
	}
	sort.SliceStable(rows, func(i, j int) bool { return rank[rows[i].Value] < rank[rows[j].Value] })
}

// isFacetError reports whether err is a facet validation failure, which is the
// caller's mistake (400) rather than a missing resource (404).
func isFacetError(err error) bool {
	return errors.Is(err, ErrInvalidLevel) || errors.Is(err, ErrInvalidFaculty) ||
		errors.Is(err, ErrInvalidDifficulty) || errors.Is(err, ErrInvalidFacetCount)
}
