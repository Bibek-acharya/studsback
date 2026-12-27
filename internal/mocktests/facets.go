package mocktests

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/shared/catalog"
)

var (
	ErrInvalidLevel      = errors.New("level is not one of the supported levels")
	ErrInvalidFaculty    = errors.New("faculty is not one of the supported faculties")
	ErrInvalidDifficulty = errors.New("difficulty must be Easy, Medium or Hard")
)

// TestFacets is the write-side bundle, embedded in the create request.
type TestFacets struct {
	Level      string `json:"level"`
	Faculty    string `json:"faculty"`
	Subject    string `json:"subject"`
	Board      string `json:"board"`
	TestType   string `json:"test_type"`
	Difficulty string `json:"difficulty"`
}

// TestFacetsPatch is the update-side bundle: a nil field is left as it was.
type TestFacetsPatch struct {
	Level      *string `json:"level"`
	Faculty    *string `json:"faculty"`
	Subject    *string `json:"subject"`
	Board      *string `json:"board"`
	TestType   *string `json:"test_type"`
	Difficulty *string `json:"difficulty"`
}

func applyFacets(test *MockTest, in TestFacets) error {
	level, ok := catalog.OneOf(in.Level, catalog.Levels)
	if !ok {
		return ErrInvalidLevel
	}
	faculty, ok := catalog.OneOf(in.Faculty, catalog.Faculties)
	if !ok {
		return ErrInvalidFaculty
	}
	difficulty, ok := catalog.OneOf(in.Difficulty, catalog.Difficulties)
	if !ok {
		return ErrInvalidDifficulty
	}
	test.Level, test.Faculty, test.Difficulty = level, faculty, difficulty
	test.Subject = catalog.CleanLabel(in.Subject, 120)
	test.Board = catalog.CleanLabel(in.Board, 120)
	test.TestType = catalog.CleanLabel(in.TestType, 40)
	return nil
}

func patchFacets(test *MockTest, in TestFacetsPatch) error {
	merged := TestFacets{
		Level: test.Level, Faculty: test.Faculty, Subject: test.Subject,
		Board: test.Board, TestType: test.TestType, Difficulty: test.Difficulty,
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
	set(&merged.TestType, in.TestType)
	set(&merged.Difficulty, in.Difficulty)
	return applyFacets(test, merged)
}

// FacetFilters are the multi-value narrowing filters of the public list: OR
// within a list, AND across lists.
type FacetFilters struct {
	Levels       []string
	Faculties    []string
	Subjects     []string
	Boards       []string
	TestTypes    []string
	Difficulties []string
	// Durations are bucket names: "under-60", "60-90", "over-90".
	Durations []string
	// MinRating keeps tests rated at least this many stars (0 = any).
	MinRating float64
}

// FacetFiltersFromQuery reads the facet query parameters.
func FacetFiltersFromQuery(c *gin.Context) FacetFilters {
	list := func(key string) []string { return catalog.SplitList(c.QueryArray(key)) }
	minRating, _ := strconv.ParseFloat(c.Query("min_rating"), 64)
	if minRating < 0 || minRating > 5 {
		minRating = 0
	}
	return FacetFilters{
		MinRating: minRating,
		Levels:    list("level"), Faculties: list("faculty"), Subjects: list("subject"),
		Boards: list("board"), TestTypes: list("test_type"),
		Difficulties: list("difficulty"), Durations: list("duration"),
	}
}

func applyFacetFilters(q *gorm.DB, f FacetFilters) *gorm.DB {
	in := func(column string, values []string) {
		if len(values) > 0 {
			q = q.Where("LOWER("+column+") IN ?", catalog.Lower(values))
		}
	}
	in("level", f.Levels)
	in("faculty", f.Faculties)
	in("subject", f.Subjects)
	in("board", f.Boards)
	in("test_type", f.TestTypes)
	in("difficulty", f.Difficulties)
	if f.MinRating > 0 {
		q = q.Where("rating_avg >= ? AND rating_count > 0", f.MinRating)
	}
	if len(f.Durations) > 0 {
		var clauses []string
		for _, bucket := range f.Durations {
			switch bucket {
			case "under-60":
				clauses = append(clauses, "(duration_minutes > 0 AND duration_minutes < 60)")
			case "60-90":
				clauses = append(clauses, "(duration_minutes BETWEEN 60 AND 90)")
			case "over-90":
				clauses = append(clauses, "duration_minutes > 90")
			}
		}
		if len(clauses) == 0 {
			// An unknown bucket matches nothing rather than everything.
			q = q.Where("1 = 0")
		} else {
			q = q.Where("(" + strings.Join(clauses, " OR ") + ")")
		}
	}
	return q
}

// FacetOption is one selectable value and how many published tests carry it.
type FacetOption struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

var facetColumns = []string{"level", "faculty", "subject", "board", "test_type", "difficulty"}

// FacetOptions counts the options for every facet over the published tests.
// Counts ignore the other active filters: it is the catalogue's vocabulary,
// which stays stable while a student narrows. The one exception is Subject,
// which follows the chosen levels and faculties.
func (r *Repository) FacetOptions(levels, faculties []string) (map[string][]FacetOption, error) {
	out := make(map[string][]FacetOption, len(facetColumns))
	for _, column := range facetColumns {
		var rows []FacetOption
		q := r.db.Model(&MockTest{}).
			Where("is_published = ?", true).Where(column + " <> ''")
		if column == "subject" {
			if len(levels) > 0 {
				q = q.Where("LOWER(level) IN ?", catalog.Lower(levels))
			}
			if len(faculties) > 0 {
				q = q.Where("LOWER(faculty) IN ?", catalog.Lower(faculties))
			}
		}
		err := q.Select(column + " AS value, COUNT(*) AS count").Group(column).
			Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		switch column {
		case "level":
			sortByOrder(rows, catalog.Levels)
		case "faculty":
			sortByOrder(rows, catalog.Faculties)
		case "difficulty":
			sortByOrder(rows, catalog.Difficulties)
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

	// Duration buckets, counted with the same ranges the duration filter uses.
	durations := []FacetOption{}
	for _, b := range []struct{ value, where string }{
		{"under-60", "duration_minutes > 0 AND duration_minutes < 60"},
		{"60-90", "duration_minutes BETWEEN 60 AND 90"},
		{"over-90", "duration_minutes > 90"},
	} {
		var n int64
		if err := r.db.Model(&MockTest{}).Where("is_published = ?", true).Where(b.where).Count(&n).Error; err != nil {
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
