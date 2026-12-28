package college

import (
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestProgramNamesAreRead(t *testing.T) {
	for _, tc := range []struct{ level, name, wantLevel, wantField string }{
		{"+2", "+2 Science", "+2", "sci"},
		{"", "+2 Management", "+2", "mgmt"},
		{"+2", "+2 Education", "+2", "hum"},
		{"A Level", "A Level - Science", "A Level", "sci"},
		{"Diploma", "Diploma in Civil Eng.", "Diploma", ""},
		{"", "BIT", "Bachelor", "it"},
		{"", "BSc CSIT", "Bachelor", "it"},
		{"", "BE Computer", "Bachelor", "eng"},
		{"", "BSc Nursing", "Bachelor", "sci"},
		{"", "BBA", "Bachelor", "mgmt"},
		{"", "BA LLB", "Bachelor", "law"},
		{"", "BA / BSW", "Bachelor", "hum"},
		{"", "MBS", "Master", "mgmt"},
		{"", "MIT", "Master", "it"},
		{"", "MA Sociology", "Master", "hum"},
		{"", "MSc Physics", "Master", "sci"},
	} {
		level := programLevel(tc.level, tc.name)
		if field := programField(level, tc.name); level != tc.wantLevel || field != tc.wantField {
			t.Errorf("%q = %q/%q, want %q/%q", tc.name, level, field, tc.wantLevel, tc.wantField)
		}
	}
}

func TestYearlyFee(t *testing.T) {
	for _, tc := range []struct {
		fee, duration string
		want          int
	}{
		{"NPR 2,80,000", "2 Years", 280000}, // the form asks for a year
		{"Rs 7.5 lakh total", "4 Years", 187500},
		{"Rs 2,500 per month", "", 30000},
		{"60000 per semester", "4 Years", 120000},
		{"Rs 50,000 - 80,000", "", 0},
		{"Contact college", "", 0},
	} {
		if got := yearlyFee(tc.fee, tc.duration); got != tc.want {
			t.Errorf("yearlyFee(%q) = %d, want %d", tc.fee, got, tc.want)
		}
	}
	if got := rupees(280000); got != "Rs 2,80,000" {
		t.Errorf("rupees = %q", got)
	}
}

func TestProgramEntry(t *testing.T) {
	for _, tc := range []struct {
		name, before string
		gpa          float64
		want         entryStatus
	}{
		{"+2 Science", "yes", 3.2, entryYes},
		{"+2 Science", "no", 3.2, entryNo},
		{"+2 Science", "wait", 3.2, entryCheck},
		{"+2 Management", "no", 1.5, entryNo},
		{"BIT", "mgm", 3, entryYes},
		{"BIT", "mg", 3, entryNo},
		{"BSc CSIT", "mgm", 3, entryNo},
		{"BE Civil", "alt", 3, entryCheck},
		{"BBA", "other", 1.7, entryCheck},
		{"BSc Nursing", "pcm", 3, entryNo},
		{"MIT", "it", 1.9, entryNo},
		{"MIT", "it", 3, entryYes},
		{"MBS", "phys", 3, entryYes},
	} {
		level := programLevel("", tc.name)
		p := recommendProgram{Name: tc.name, Level: level, Field: programField(level, tc.name)}
		if got := programEntry(p, CollegeRecommenderRequest{Level: level, Before: tc.before, GPA: tc.gpa}); got != tc.want {
			t.Errorf("%s after %q with %.1f = %s, want %s", tc.name, tc.before, tc.gpa, got, tc.want)
		}
	}
}

func TestMatchCollege(t *testing.T) {
	courses := []byte(`[{"name":"+2 Science","fees":"NPR 2,00,000"},{"name":"+2 Management","fees":"NPR 1,00,000"},{"name":"BBA"}]`)
	college := recommendCandidate{Name: "A", Location: "Kamalpokhari, Kathmandu", Type: "Private", Programs: firstPrograms(courses)}
	req := CollegeRecommenderRequest{Level: "+2", Before: "yes", Field: "sci", GPA: 3, Budget: 200000, Province: "Bagmati", District: "Kathmandu"}

	fit, ok := matchCollege(college, req)
	if !ok || fit.Course != "+2 Science" || fit.YearlyFee != 200000 || len(fit.Courses) != 2 {
		t.Fatalf("match = %+v, %v", fit, ok)
	}
	// Nothing is known about quality, so it counts as half: 100 - 15/2.
	if fit.Breakdown.Quality != nil || fit.MatchScore != 93 {
		t.Errorf("score = %d, quality = %v", fit.MatchScore, fit.Breakdown.Quality)
	}

	dear, far, unlisted := req, req, req
	dear.Budget = 160000
	far.Province, far.District = "Koshi", ""
	unlisted.Must, unlisted.Shift = []string{"library"}, "Morning"
	for name, worse := range map[string]CollegeRecommenderRequest{"fees": dear, "place": far, "unlisted": unlisted} {
		got, _ := matchCollege(college, worse)
		if got.MatchScore >= fit.MatchScore {
			t.Errorf("%s did not lower the match: %d", name, got.MatchScore)
		}
		if !slices.ContainsFunc(got.Reasons, func(r CollegeRecommendationReason) bool { return !r.OK }) {
			t.Errorf("%s gave no warning: %+v", name, got.Reasons)
		}
	}

	req.Before = "no"
	if _, ok := matchCollege(college, req); ok {
		t.Error("a college with no course the student can join must be left out")
	}
	req.Field, req.Like = "any", "money"
	if got, ok := matchCollege(college, req); !ok || got.Course != "+2 Management" {
		t.Errorf("an unsure student should get the course they enjoy: %+v", got)
	}
}

func TestDistrictOf(t *testing.T) {
	for location, want := range map[string][2]string{
		"Kamalpokhari, Kathmandu": {"Kathmandu", "Bagmati"},
		"Lakeside, Pokhara":       {"Kaski", "Gandaki"},
		"Koshi Province":          {"", "Koshi"},
		"Darjeeling":              {"", ""},
	} {
		if d, p := districtOf(location); d != want[0] || p != want[1] {
			t.Errorf("districtOf(%q) = %q, %q", location, d, p)
		}
	}
}

// A college and an unlinked institution may share a number; neither may take
// on the other's courses, reviews or questionnaire answers.
func TestRecommendationCandidatesKeepRecordsApart(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&College{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE institution_users (id INTEGER PRIMARY KEY, college_id INTEGER, institution_name TEXT, district TEXT, province TEXT, affiliation TEXT,
			university_affiliations TEXT, logo_url TEXT, verified BOOLEAN, claimed BOOLEAN, organization_type TEXT, status TEXT, profile_status TEXT, preferences TEXT, profile_data TEXT, deleted_at DATETIME)`,
		`CREATE TABLE institution_settings (id INTEGER PRIMARY KEY, institution_id INTEGER, public_profile BOOLEAN)`,
		`CREATE TABLE institution_programs (id INTEGER PRIMARY KEY, institution_id INTEGER, name TEXT, fee TEXT, eligibility TEXT, status TEXT, deleted_at DATETIME)`,
		`CREATE TABLE universities (id INTEGER PRIMARY KEY, name TEXT, deleted_at DATETIME)`,
		`CREATE TABLE scholarships (id INTEGER PRIMARY KEY, institution_id INTEGER, status TEXT, deleted_at DATETIME)`,
		`CREATE TABLE reviews (id INTEGER PRIMARY KEY, college_id INTEGER, institution_id INTEGER, ratings TEXT, is_published BOOLEAN, deleted_at DATETIME)`,
		`INSERT INTO colleges (id, name, location, courses, university_affiliations) VALUES (2, 'College Two', 'Kathmandu', '[{"name":"BBA"}]', '[7]'), (3, 'College Three', 'Kaski', '[{"name":"BBS"}]', '[]')`,
		`INSERT INTO universities (id, name) VALUES (7, 'Tribhuvan University')`,
		`INSERT INTO institution_users (id, college_id, institution_name, district, status, profile_status, preferences, profile_data) VALUES
			(2, 0, 'Institution Two', 'Morang', 'approved', 'published', '{"preferences":{"q":"Hostel & Accommodation"}}', '{"courses_data":[{"courseName":"BIT"}],"facilities_data":[{"heading":"Library"}]}'),
			(8, 3, 'Three Account', 'Kaski', 'approved', 'published', NULL, '{}'),
			(9, 0, 'Draft', 'Kaski', 'approved', 'draft', NULL, '{}'),
			(10, 0, 'Hidden', 'Kaski', 'approved', 'published', NULL, '{}')`,
		`INSERT INTO institution_settings (institution_id, public_profile) VALUES (10, false)`,
		`INSERT INTO institution_programs (institution_id, name, status) VALUES (8, 'BCA', 'active')`,
		`INSERT INTO reviews (college_id, institution_id, ratings, is_published) VALUES (2, 0, '{"Social & Campus Life":4}', true), (0, 2, '{"Social & Campus Life":2}', true)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}

	candidates, err := NewRepository(db).FindRecommendationCandidates()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]recommendCandidate{}
	for _, c := range candidates {
		byID[c.ID] = c
	}
	college, institution, linked := byID[2], byID[-2], byID[3]
	if len(candidates) != 3 {
		t.Errorf("got %d candidates, want 3: %+v", len(candidates), candidates)
	}
	if college.InstitutionID != 0 || college.Programs[0].Name != "BBA" || college.Rating != 4 || len(college.Facilities) != 0 || college.Affiliation != "Tribhuvan University" {
		t.Errorf("college 2 = %+v", college)
	}
	if institution.InstitutionID != 2 || institution.Programs[0].Name != "BIT" || institution.Rating != 2 || !slices.Equal(institution.Facilities, []string{"Library", "Hostel & Accommodation"}) {
		t.Errorf("institution 2 = %+v", institution)
	}
	if linked.InstitutionID != 8 || linked.Programs[0].Name != "BBS" {
		t.Errorf("college 3 = %+v", linked)
	}
}
