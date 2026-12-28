package scholarship

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var testNow = time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)

func list(values ...string) []byte {
	raw, _ := json.Marshal(values)
	return raw
}

func details(items ...DetailField) []byte {
	raw, _ := json.Marshal(items)
	return raw
}

// The wording of these comes from published notices.
var (
	journalism = Scholarship{
		Title: "Journalism Scholarship for Bachelor Students 2083/84", EducationLevel: "Bachelor's Degree", CoverageArea: "All over Nepal",
		FieldOfStudy: list("Journalism and Mass Communication"), Deadline: time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC),
		Description: "<p>Contact:&nbsp;the department</p><p>14 seats</p>",
		BasicEligibilityCriteria: list("Nepali citizen", "Now studying journalism at bachelor level",
			"Final-year students must have at least 6 months of study left"),
		ScholarshipTypes: details(DetailField{Type: "Open"}, DetailField{Type: "Women"}, DetailField{Type: "Dalit, Muslim, Disability"}),
	}
	workerChildren = Scholarship{
		Title: "Foreign Employment Children's Scholarship", EducationLevel: "Other", EducationLevelOther: "School level (Nursery to Class 12)",
		FieldOfStudy: list("School education (Nursery to Class 12)"),
		BasicEligibilityCriteria: list("Parent went abroad for work with labour approval",
			"Parent died, was disabled or became ill, and 100% aid was received from the Board", "Child is under 18 years old"),
	}
	renewal = Scholarship{
		Title: "UGC Higher Education Scholarship Renewal", EducationLevel: "Bachelor's Degree", FieldOfStudy: list("All subjects (bachelor and master)"),
		ScholarshipSubtitle: "Only for students who already receive the UGC scholarship",
	}
	lawEntrance = Scholarship{
		Title: "LLB and BID Scholarship Entrance 2083", EducationLevel: "Bachelor's Degree", FieldOfStudy: list("Law (LLB) and Interior Design (BID)"),
		SelectionProcessSteps: details(DetailField{Title: "Take the entrance exam"}), Deadline: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	}
	campusLaw = Scholarship{
		Title: "BA LLB Scholarship", EducationLevel: "Bachelor's Degree", FieldOfStudy: list("Law (BA LLB)"),
		BasicEligibilityCriteria: list("Studying in the first semester of BA LLB at Prithvi Narayan Campus (2083/84)",
			"For reserved scholarships: SEE and +2 passed from a public or community school"),
		RequiredDocuments: list("Copy of BA LLB entrance result sheet"),
	}
	conservation = Scholarship{
		Title: "Conservation Grant", EducationLevel: "Master's Degree", FieldOfStudy: list("Forestry", "Environmental Science"),
		BasicEligibilityCriteria: list("Final year of an M.Sc. in Forestry"), RequiredDocuments: list("Project proposal"),
	}
	labour = Scholarship{
		Title: "Labour Studies Master's Scholarship", EducationLevel: "Master's Degree", FieldOfStudy: list("Labour Studies"),
		ScholarshipSubtitle: "First semester support for new students", Description: "First semester scholarships for 10 new students",
		BasicEligibilityCriteria: list("Pass the TU entrance exam for Labour Studies"),
	}
	gradeSix = Scholarship{Title: "English Access", EducationLevel: "Other", EducationLevelOther: "Grade 6, 7 and 8", FieldOfStudy: list("English language")}
	mext     = Scholarship{
		Title: "MEXT Scholarship for study in Japan", EducationLevel: "Bachelor's Degree", CoverageArea: "All over Nepal", Location: "Kathmandu",
		BasicEligibilityCriteria: list("At least 70% marks in +2", "Must be under 25 years", "IELTS or TOEFL score"),
	}
	needy = Scholarship{
		Title: "Province Scholarship", EducationLevel: "Bachelor's Degree", CoverageArea: "Bagmati Province", FieldOfStudy: list("Any subject"),
		BasicEligibilityCriteria: list("Minimum GPA of 3.0", "Students from low-income families"),
	}
)

func TestMatchScholarship(t *testing.T) {
	bachelor := func(change func(*ScholarshipRecommendRequest)) ScholarshipRecommendRequest {
		req := ScholarshipRecommendRequest{
			Level: "Bachelor", Study: "both", Stage: "new", School: "public", Field: "law", GPA: 3.2, Province: "Bagmati",
			Age: "u21", Income: "low", Passport: "yes", English: "can", Will: []string{"entrance"},
		}
		if change != nil {
			change(&req)
		}
		return req
	}
	master := func(field, stage string) ScholarshipRecommendRequest {
		return ScholarshipRecommendRequest{Level: "Master", Study: "nepal", Stage: stage, Field: field, GPA: 3, Income: "mid"}
	}
	plusTwo := ScholarshipRecommendRequest{Level: "+2", Stage: "first", Field: "sci", GPA: 3, Income: "low"}
	migrant := plusTwo
	migrant.Groups = []string{"migrant"}

	for _, test := range []struct {
		name  string
		s     Scholarship
		req   ScholarshipRecommendRequest
		found bool
		fits  bool
		says  string
	}{
		{"already studying the course", journalism, bachelor(func(r *ScholarshipRecommendRequest) { r.Field, r.Stage = "media", "later" }), true, true, "You are already studying a Bachelor"},
		{"must have joined", journalism, bachelor(func(r *ScholarshipRecommendRequest) { r.Field = "media" }), true, false, "You must already be studying a Bachelor."},
		{"reserved seats", journalism, bachelor(func(r *ScholarshipRecommendRequest) { r.Field, r.Stage, r.Groups = "media", "first", []string{"women"} }), true, true, "Has reserved seats for women students"},
		{"another course", journalism, bachelor(nil), true, false, "It does not cover Law."},
		{"worker's child", workerChildren, migrant, true, true, "You must be under 18"},
		{"not a worker's child", workerChildren, plusTwo, true, false, "It is for children of affected foreign workers."},
		{"renewal", renewal, bachelor(nil), true, false, "It is only for students who already receive it."},
		{"renewal covers Master too", renewal, master("it", "first"), true, false, "It is only for students who already receive it."},
		{"entrance, not joined", lawEntrance, bachelor(nil), true, true, "You are ready for an entrance exam"},
		{"design is Humanities and Design", lawEntrance, bachelor(func(r *ScholarshipRecommendRequest) { r.Field = "hum" }), true, true, "Covers Law (LLB) and Interior Design (BID)"},
		{"entrance, joined", lawEntrance, bachelor(func(r *ScholarshipRecommendRequest) { r.Stage = "first" }), true, false, "It is only for students who have not joined yet."},
		{"first semester, not joined", campusLaw, bachelor(nil), true, true, "Apply after you join first year"},
		{"first semester, too late", campusLaw, bachelor(func(r *ScholarshipRecommendRequest) { r.Stage = "later" }), true, false, "It is only for first-year students."},
		{"reserved for community schools is open to others", campusLaw, bachelor(func(r *ScholarshipRecommendRequest) { r.Stage, r.School = "first", "private" }), true, true, "You are a first-year student"},
		{"final year", conservation, master("sci", "later"), true, true, "Needs an essay or study plan"},
		{"not the final year", conservation, master("sci", "first"), true, false, "It is only for final-year students."},
		{"first semester money is not a first-year rule", labour, master("hum", "new"), true, true, "Needs an entrance exam"},
		{"school grades are another level", gradeSix, plusTwo, false, false, ""},
		{"level differs", conservation, bachelor(nil), false, false, ""},
		{"abroad", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.GPA = 3 }), true, true, "Asks for about 70%, so check your marksheet"},
		{"abroad, Nepal only", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.Study = "nepal" }), false, false, ""},
		{"abroad, another country", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.Countries = []string{"India"} }), false, false, ""},
		{"Nepal, abroad only", lawEntrance, bachelor(func(r *ScholarshipRecommendRequest) { r.Study = "abroad" }), false, false, ""},
		{"too old", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.Age = "u30" }), true, false, "You must be under 25."},
		{"marks far below", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.GPA = 2 }), true, false, "It asks for about 70% marks."},
		{"no passport", mext, bachelor(func(r *ScholarshipRecommendRequest) { r.Passport = "no" }), true, true, "You need a passport first"},
		{"GPA, income and province fit", needy, bachelor(nil), true, true, "You live in Bagmati Province"},
		{"GPA below", needy, bachelor(func(r *ScholarshipRecommendRequest) { r.GPA = 2.9 }), true, false, "It asks for GPA 3.00 or above."},
		{"income above", needy, bachelor(func(r *ScholarshipRecommendRequest) { r.Income = "high" }), true, false, "Your family income is above its limit."},
		{"another province", needy, bachelor(func(r *ScholarshipRecommendRequest) { r.Province = "Koshi" }), true, false, "It is only for Bagmati Province."},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, found := matchScholarship(test.s, test.req, testNow)
			if found != test.found || result.Fits != test.fits {
				t.Fatalf("found %v fits %v, want %v %v: %+v", found, result.Fits, test.found, test.fits, result.Reasons)
			}
			if found && !slices.ContainsFunc(result.Reasons, func(r RecommendReason) bool { return r.Text == test.says }) {
				t.Errorf("reasons %+v do not say %q", result.Reasons, test.says)
			}
			if found && (result.Fits && result.Score < 46 || !result.Fits && result.Score > 50) {
				t.Errorf("score %d does not agree with fits %v", result.Score, result.Fits)
			}
		})
	}
}

func TestMatchScholarshipUnansweredNeverRulesOut(t *testing.T) {
	for _, s := range []Scholarship{journalism, lawEntrance, campusLaw, mext, needy} {
		if result, ok := matchScholarship(s, ScholarshipRecommendRequest{Level: "Bachelor"}, testNow); !ok || !result.Fits {
			t.Errorf("%s: ok %v, reasons %+v", s.Title, ok, result.Reasons)
		}
	}
}

func TestMatchScholarshipDetails(t *testing.T) {
	result, _ := matchScholarship(lawEntrance, ScholarshipRecommendRequest{Level: "Bachelor"}, testNow)
	if result.DaysLeft == nil || *result.DaysLeft != 1 {
		t.Errorf("days left = %v, want 1", result.DaysLeft)
	}
	result, _ = matchScholarship(journalism, ScholarshipRecommendRequest{Level: "Bachelor"}, testNow)
	if result.About != "Contact: the department\n14 seats" {
		t.Errorf("about = %q", result.About)
	}
	if result, _ = matchScholarship(renewal, ScholarshipRecommendRequest{}, testNow); result.DaysLeft != nil {
		t.Errorf("days left without a deadline = %v", *result.DaysLeft)
	}
	if w := recommendWeights; w.Course+w.Marks+w.Studies+w.About+w.Ready+w.Time != 100 {
		t.Error("the weights do not add up to 100")
	}
}

func TestFindAllForRecommendationOnlyOpen(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&Scholarship{}); err != nil {
		t.Fatal(err)
	}
	today := nepalToday(time.Now())
	for _, s := range []Scholarship{
		{Slug: "undated", Status: "open"},
		{Slug: "next-week", Status: "open", Deadline: today.AddDate(0, 0, 7)},
		{Slug: "today", Status: "published", Deadline: today},
		{Slug: "past", Status: "open", Deadline: today.AddDate(0, 0, -1)},
		{Slug: "draft", Status: "draft", Deadline: today.AddDate(0, 0, 7)},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := NewRepository(db).FindAllForRecommendation()
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, row := range rows {
		slugs = append(slugs, row.Slug)
	}
	if !slices.Equal(slugs, []string{"today", "next-week", "undated"}) {
		t.Errorf("found %v", slugs)
	}
}
