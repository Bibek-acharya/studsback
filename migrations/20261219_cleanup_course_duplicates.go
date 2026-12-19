// migrations/20261219_cleanup_course_duplicates.go
//
// Data cleanup for courses, fees and affiliations (Task 16, tickets B15/B16).
//
// The schema drift this has to survive is the whole design constraint: the
// courses table may or may not have a college_id (the current model does not,
// older databases do), course references exist both as real foreign keys and
// as bare course_id columns, and the college link now lives in
// college_university_courses. Every step therefore asks information_schema
// what the database actually has and skips what it does not, which also makes
// the whole function safe to run on every boot.

package migrations

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/shared/logger"

	"gorm.io/gorm"
)

// feeRangePattern is the fee range shape from the task brief. The number
// groups are matched loosely ([digits and commas]) and re-grouped after
// parsing, which is what fixes commas in the wrong places.
var feeRangePattern = regexp.MustCompile(`NPR\s*([\d,]+)\s*[-–]\s*NPR\s*([\d,]+)`)

// courseFeeColumns are the text fee columns normalized on every course.
var courseFeeColumns = []string{"est_fee", "govt_fee", "private_fee"}

// courseReferenceColumnNames are the column names that reference courses when
// the schema has no foreign-key constraint to discover.
var courseReferenceColumnNames = []string{"course_id", "global_course_id"}

// CleanupCourseDuplicates normalizes fee strings, merges near-duplicate
// courses by (lower(title), college_id) keeping the lowest id, repoints the
// references to the merged rows, soft-deletes the rest, and fills an empty
// course affiliation from the parent college's university.
//
// Idempotent: merged rows are soft-deleted and so no longer grouped, fee
// normalization is a fixed point, and affiliation is only written where empty.
func CleanupCourseDuplicates(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("migrations: no database handle")
	}

	columns, err := tableColumns(db, "courses")
	if err != nil {
		return err
	}
	if len(columns) == 0 {
		// No courses table: nothing to clean.
		return nil
	}

	if err := normalizeCourseFees(db, columns); err != nil {
		return err
	}
	merged, err := mergeDuplicateCourses(db, columns)
	if err != nil {
		return err
	}
	if err := fillCourseAffiliations(db, columns); err != nil {
		return err
	}
	if merged > 0 {
		logger.Info("course cleanup: merged duplicate courses", "groups", merged)
	}
	return nil
}

// tableColumns returns the columns of table in the schema unqualified queries
// resolve to, i.e. the one the migration itself writes to.
func tableColumns(db *gorm.DB, table string) (map[string]bool, error) {
	type columnRow struct{ ColumnName string }
	var rows []columnRow
	if err := db.Raw(`SELECT column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ?
		ORDER BY ordinal_position`, table).Scan(&rows).Error; err != nil {
		return nil, err
	}
	columns := make(map[string]bool, len(rows))
	for _, row := range rows {
		columns[row.ColumnName] = true
	}
	return columns, nil
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// normalizeCourseFees rewrites every parseable fee range into the canonical
// "NPR 300,000 - NPR 1,200,000" form and turns the NOT-STATED placeholder into
// NULL, which the UI renders as "Fee not listed".
func normalizeCourseFees(db *gorm.DB, columns map[string]bool) error {
	for _, column := range courseFeeColumns {
		if !columns[column] {
			continue
		}
		quoted := quoteIdentifier(column)

		type feeRow struct {
			ID    int64
			Value *string
		}
		var rows []feeRow
		if err := db.Raw(fmt.Sprintf(
			`SELECT id, %s AS value FROM courses WHERE %s IS NOT NULL AND btrim(%s) <> ''`,
			quoted, quoted, quoted)).Scan(&rows).Error; err != nil {
			return err
		}

		for _, row := range rows {
			value := strings.TrimSpace(*row.Value)

			if strings.EqualFold(value, "NOT-STATED") {
				if err := db.Exec(`UPDATE courses SET `+quoted+` = NULL WHERE id = ?`, row.ID).Error; err != nil {
					return err
				}
				continue
			}

			normalized := normalizeFeeRanges(value)
			if normalized == value {
				continue
			}
			if err := db.Exec(`UPDATE courses SET `+quoted+` = ? WHERE id = ?`, normalized, row.ID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// normalizeFeeRange re-groups a matched range: commas are removed by the
// parse and re-inserted every three digits by the format.
func normalizeFeeRange(value string) (string, bool) {
	lo, hi, ok := parseFeeRangeNumbers(value)
	if !ok {
		return "", false
	}
	return formatFeeRange(lo, hi), true
}

// normalizeFeeRanges rewrites every matched range inside value and leaves the
// surrounding text ("per year", extra ranges, notes) untouched.
func normalizeFeeRanges(value string) string {
	return feeRangePattern.ReplaceAllStringFunc(value, func(match string) string {
		if normalized, ok := normalizeFeeRange(match); ok {
			return normalized
		}
		return match
	})
}

func parseFeeRangeNumbers(value string) (int64, int64, bool) {
	m := feeRangePattern.FindStringSubmatch(value)
	if m == nil {
		return 0, 0, false
	}
	lo, ok := parseFeeAmount(m[1])
	if !ok {
		return 0, 0, false
	}
	hi, ok := parseFeeAmount(m[2])
	if !ok {
		return 0, 0, false
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	return lo, hi, true
}

func parseFeeAmount(digits string) (int64, bool) {
	n, err := strconv.ParseInt(strings.ReplaceAll(digits, ",", ""), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func formatFeeRange(lo, hi int64) string {
	return fmt.Sprintf("NPR %s - NPR %s", groupThousands(lo), groupThousands(hi))
}

func groupThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

type courseGroupRow struct {
	TitleKey  string
	CollegeID *int64
	ID        int64
}

// mergeDuplicateCourses groups active courses by (lower(title), college_id)
// when the column exists, or by lower(title) alone when it does not, and
// merges every group larger than one. It returns the number of merged groups.
func mergeDuplicateCourses(db *gorm.DB, columns map[string]bool) (int, error) {
	if !columns["title"] || !columns["deleted_at"] {
		// Without a title there is nothing to compare and without deleted_at
		// the duplicates cannot be retired, so do not touch them.
		return 0, nil
	}

	byCollege := columns["college_id"]
	query := `SELECT lower(title) AS title_key, id FROM courses
		WHERE deleted_at IS NULL ORDER BY 1, 2`
	if byCollege {
		query = `SELECT lower(title) AS title_key, college_id, id FROM courses
			WHERE deleted_at IS NULL ORDER BY 1, 2, 3`
	}
	var rows []courseGroupRow
	if err := db.Raw(query).Scan(&rows).Error; err != nil {
		return 0, err
	}

	references, err := courseReferences(db)
	if err != nil {
		return 0, err
	}

	merged := 0
	for i := 0; i < len(rows); {
		j := i + 1
		for j < len(rows) &&
			rows[j].TitleKey == rows[i].TitleKey &&
			sameCourseCollege(rows[j].CollegeID, rows[i].CollegeID) {
			j++
		}
		if j-i > 1 {
			ids := make([]int64, 0, j-i)
			for k := i; k < j; k++ {
				ids = append(ids, rows[k].ID)
			}
			if err := mergeCourseGroup(db, columns, references, ids); err != nil {
				return merged, err
			}
			merged++
		}
		i = j
	}
	return merged, nil
}

func sameCourseCollege(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

type courseReference struct {
	TableSchema string
	TableName   string
	ColumnName  string
}

// courseReferences finds every column that points at courses: declared
// foreign keys first, then conventionally named columns for schemas (like this
// one) that never declared the constraints.
func courseReferences(db *gorm.DB) ([]courseReference, error) {
	var references []courseReference
	if err := db.Raw(`
		SELECT DISTINCT tc.table_schema, tc.table_name, kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON kcu.constraint_name = tc.constraint_name
		 AND kcu.constraint_schema = tc.constraint_schema
		JOIN information_schema.constraint_column_usage ccu
		  ON ccu.constraint_name = tc.constraint_name
		 AND ccu.constraint_schema = tc.constraint_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
		  AND ccu.table_name = 'courses'
		  AND ccu.column_name = 'id'`).Scan(&references).Error; err != nil {
		return nil, err
	}

	var named []courseReference
	if err := db.Raw(`
		SELECT table_schema, table_name, column_name
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name <> 'courses'
		  AND column_name IN ?
		  AND table_name IN (
			SELECT table_name FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'
		  )`, courseReferenceColumnNames).Scan(&named).Error; err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(references)+len(named))
	unique := references[:0]
	for _, ref := range append(references, named...) {
		key := ref.TableSchema + "." + ref.TableName + "." + ref.ColumnName
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, ref)
	}
	return unique, nil
}

// mergeCourseGroup repoints every reference from the duplicates to the kept
// row, widens the kept row's fee ranges to span the group, then soft-deletes
// the duplicates.
func mergeCourseGroup(db *gorm.DB, columns map[string]bool, references []courseReference, ids []int64) error {
	keep, duplicates := ids[0], ids[1:]

	for _, ref := range references {
		quoted := quoteIdentifier(ref.ColumnName)
		sql := fmt.Sprintf(`UPDATE %s.%s SET %s = ? WHERE %s IN ?`,
			quoteIdentifier(ref.TableSchema), quoteIdentifier(ref.TableName),
			quoted, quoted)
		if err := db.Exec(sql, keep, duplicates).Error; err != nil {
			return fmt.Errorf("repoint %s.%s.%s: %w", ref.TableSchema, ref.TableName, ref.ColumnName, err)
		}
	}

	for _, column := range courseFeeColumns {
		if !columns[column] {
			continue
		}
		if err := mergeCourseFeeColumn(db, column, keep, ids); err != nil {
			return err
		}
	}

	return db.Exec(`UPDATE courses SET deleted_at = ? WHERE id IN ?`, time.Now(), duplicates).Error
}

// mergeCourseFeeColumn writes the min/max span of every parseable range in the
// group back to the kept row, so a merged course advertises the whole range.
func mergeCourseFeeColumn(db *gorm.DB, column string, keep int64, ids []int64) error {
	quoted := quoteIdentifier(column)

	type feeValueRow struct{ Value string }
	var rows []feeValueRow
	if err := db.Raw(fmt.Sprintf(
		`SELECT %s AS value FROM courses WHERE id IN ? AND %s IS NOT NULL AND btrim(%s) <> ''`,
		quoted, quoted, quoted), ids).Scan(&rows).Error; err != nil {
		return err
	}

	var lo, hi int64
	found := false
	for _, row := range rows {
		l, h, ok := parseFeeRangeNumbers(row.Value)
		if !ok {
			continue
		}
		if !found || l < lo {
			lo = l
		}
		if !found || h > hi {
			hi = h
		}
		found = true
	}
	if !found {
		return nil
	}

	// Rewrite only the range the kept row already carries, so a suffix like
	// "per year" or a note survives the merge.
	span := formatFeeRange(lo, hi)
	type keptFeeRow struct{ Value *string }
	var kept keptFeeRow
	if err := db.Raw(fmt.Sprintf(
		`SELECT %s AS value FROM courses WHERE id = ?`, quoted), keep).Scan(&kept).Error; err != nil {
		return err
	}
	value := ""
	if kept.Value != nil {
		value = *kept.Value
	}
	updated := span
	if loc := feeRangePattern.FindStringIndex(value); loc != nil {
		updated = value[:loc[0]] + span + value[loc[1]:]
	}
	return db.Exec(`UPDATE courses SET `+quoted+` = ? WHERE id = ?`, updated, keep).Error
}

// fillCourseAffiliations copies the university name onto courses with an empty
// affiliation. Two sources are tried, in the order the schema evolved:
// courses.college_id -> colleges.university_id when both exist, and otherwise
// (or additionally) the college offerings of the course.
func fillCourseAffiliations(db *gorm.DB, columns map[string]bool) error {
	if !columns["affiliation"] {
		return nil
	}
	universities, err := tableColumns(db, "universities")
	if err != nil {
		return err
	}
	if len(universities) == 0 {
		return nil
	}

	if columns["college_id"] {
		colleges, err := tableColumns(db, "colleges")
		if err != nil {
			return err
		}
		if colleges["university_id"] {
			if err := db.Exec(`
				UPDATE courses c
				SET affiliation = u.name
				FROM colleges col
				JOIN universities u ON u.id = col.university_id
				WHERE c.college_id = col.id
				  AND (c.affiliation IS NULL OR btrim(c.affiliation) = '')
				  AND u.name <> ''`).Error; err != nil {
				return err
			}
		}
	}

	offerings, err := tableColumns(db, "college_university_courses")
	if err != nil {
		return err
	}
	if !offerings["course_id"] || !offerings["university_id"] {
		return nil
	}
	activeFilter := ""
	if offerings["deleted_at"] {
		activeFilter = "AND cuc.deleted_at IS NULL"
	}
	return db.Exec(`
		UPDATE courses c
		SET affiliation = u.name
		FROM (
			SELECT course_id, MIN(university_id) AS university_id
			FROM college_university_courses cuc
			WHERE university_id IS NOT NULL ` + activeFilter + `
			GROUP BY course_id
		) offering
		JOIN universities u ON u.id = offering.university_id
		WHERE c.id = offering.course_id
		  AND (c.affiliation IS NULL OR btrim(c.affiliation) = '')
		  AND u.name <> ''`).Error
}
