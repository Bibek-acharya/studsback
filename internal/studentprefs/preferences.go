// Package studentprefs holds what students tell us about themselves. It is its
// own package because auth, college and scholarship all need it, and auth
// already imports college.
package studentprefs

import (
	"database/sql/driver"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// Preferences is stored in the pref_* columns of users. The API nests the
// answers under "preferences", as it did when all of this was one JSON column.
type Preferences struct {
	// Role is the persona the client chose. It is never used for authorization.
	Role                string         `json:"role"`
	PreferenceFlow      string         `gorm:"column:flow" json:"preference_flow"`
	Preferences         StudentAnswers `gorm:"embedded" json:"preferences"`
	CompletedAt         *time.Time     `json:"completed_at"`
	OnboardingCompleted bool           `json:"onboarding_completed"`
}

// StudentAnswers has one field per question. The json name is the key clients
// send; an unanswered question is empty and left out of responses.
type StudentAnswers struct {
	// Onboarding page.
	CurrentStatus       string   `json:"current_status,omitempty"`
	StudyStage          string   `json:"study_stage,omitempty"`
	Stream              string   `json:"stream,omitempty"`
	TechnicalField      string   `json:"technical_field,omitempty"`
	TechnicalLevel      string   `json:"technical_level,omitempty"`
	CurrentCourse       string   `json:"current_course,omitempty"`
	University          string   `json:"university,omitempty"`
	CurrentActivity     string   `json:"current_activity,omitempty"`
	LastLevel           string   `json:"last_level,omitempty"`
	ChildLevel          string   `json:"child_level,omitempty"`
	WantsToJoin         string   `json:"wants_to_join,omitempty"`
	StudyPlace          string   `json:"study_place,omitempty"`
	District            string   `json:"district,omitempty"`
	MainPlan            string   `json:"main_plan,omitempty"`
	InterestedCourses   TextList `json:"interested_courses,omitempty"`
	Goals               TextList `json:"goals,omitempty"`
	InterestedCountries TextList `json:"interested_countries,omitempty"`
	Priorities          TextList `json:"priorities,omitempty"`
	NotificationTopics  TextList `json:"notification_topics,omitempty"`
	HeardFrom           string   `json:"heard_from,omitempty"`

	// My Profile and the preferences dialog.
	TargetLevel             string   `json:"target_level,omitempty"`
	PreferredField          string   `json:"preferred_field,omitempty"`
	PreferredSpecialization string   `json:"preferred_specialization,omitempty"`
	PreferredProvince       string   `json:"preferred_province,omitempty"`
	PreferredDistrict       string   `json:"preferred_district,omitempty"`
	BudgetRange             string   `json:"budget_range,omitempty"`
	TuitionBudgetRange      string   `json:"tuition_budget_range,omitempty"`
	LivingExpenseBudget     string   `json:"living_expense_budget,omitempty"`
	FundingSources          TextList `json:"funding_sources,omitempty"`
	WillingLoan             string   `json:"willing_loan,omitempty"`
	ScholarshipRequired     string   `json:"scholarship_required,omitempty"`
	ScholarshipType         string   `json:"scholarship_type,omitempty"`

	// Registration.
	EducationLevel string `json:"education_level,omitempty"`

	// Asked by earlier onboarding screens; kept for the students who answered.
	ContactNumber            string   `json:"contact_number,omitempty"`
	SchoolType               string   `json:"school_type,omitempty"`
	RecentSchoolName         string   `json:"recent_school_name,omitempty"`
	Elective                 string   `json:"elective,omitempty"`
	Province                 string   `json:"province,omitempty"`
	LocalLevel               string   `json:"local_level,omitempty"`
	InterestedSubject        string   `json:"interested_subject,omitempty"`
	InterestedCity           string   `json:"interested_city,omitempty"`
	CollegeName              string   `json:"college_name,omitempty"`
	Course                   string   `json:"course,omitempty"`
	CollegeType              string   `json:"college_type,omitempty"`
	InterestedBachelorCourse string   `json:"interested_bachelor_course,omitempty"`
	TargetExams              TextList `json:"target_exams,omitempty"`
	PreferredLocation        string   `json:"preferred_location,omitempty"`
	Interest                 string   `json:"interest,omitempty"`
	// Read by the college and scholarship recommenders.
	Fields TextList `json:"fields,omitempty"`
}

// Merge applies the given answers and leaves every question that is not
// mentioned as it was; null or an empty value clears one. It returns the keys
// that match no question, sorted.
func (a *StudentAnswers) Merge(answers map[string]interface{}) (unknown []string) {
	target := reflect.ValueOf(a).Elem()
	fields := make(map[string]reflect.Value, target.NumField())
	for i := 0; i < target.NumField(); i++ {
		key, _, _ := strings.Cut(target.Type().Field(i).Tag.Get("json"), ",")
		fields[key] = target.Field(i)
	}
	for key, value := range answers {
		field, ok := fields[key]
		if !ok {
			unknown = append(unknown, key)
			continue
		}
		list := answerList(value)
		if field.Kind() == reflect.Slice {
			field.Set(reflect.ValueOf(list))
		} else {
			field.SetString(strings.Join(list, ", "))
		}
	}
	sort.Strings(unknown)
	return unknown
}

func answerList(value interface{}) TextList {
	var text string
	switch v := value.(type) {
	case nil:
	case []interface{}:
		var list TextList
		for _, item := range v {
			list = append(list, answerList(item)...)
		}
		return list
	case string:
		text = v
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		text = fmt.Sprint(v)
	}
	if text == "" {
		return nil
	}
	return TextList{text}
}

// TextList is a text[] column. SQLite, used in tests, keeps the same array
// literal as text.
type TextList []string

// GormDataType tells GORM this slice is a column and not a relation.
func (TextList) GormDataType() string { return "text" }

func (TextList) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "postgres" {
		return "text[]"
	}
	return "text"
}

func (l TextList) Value() (driver.Value, error) {
	if len(l) == 0 {
		return nil, nil
	}
	literal, err := pgtype.NewMap().Encode(pgtype.TextArrayOID, pgtype.TextFormatCode, []string(l), nil)
	return string(literal), err
}

func (l *TextList) Scan(src interface{}) error {
	*l = nil
	if src == nil {
		return nil
	}
	return pgtype.NewMap().SQLScanner((*[]string)(l)).Scan(src)
}

// userRow is the slice of the users table this package reads and writes.
// auth.User embeds the same columns.
type userRow struct {
	ID          uint
	Preferences *Preferences `gorm:"embedded;embeddedPrefix:pref_"`
}

func (userRow) TableName() string { return "users" }

// Load returns a user's preferences.
func Load(db *gorm.DB, userID uint) (*Preferences, error) {
	var row userRow
	if err := db.First(&row, userID).Error; err != nil {
		return nil, err
	}
	return row.Preferences, nil
}

// Save writes a user's preferences and no other column.
func Save(db *gorm.DB, userID uint, prefs *Preferences) error {
	return db.Select("*").Omit("id").Updates(&userRow{ID: userID, Preferences: prefs}).Error
}
