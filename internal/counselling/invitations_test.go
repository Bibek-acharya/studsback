package counselling

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type invEnv struct {
	t      *testing.T
	db     *gorm.DB
	router *gin.Engine
	notes  *captureNotifier
}

// Institution 55 (college 1) has been messaged by student 7 and applied to by
// student 8. Student 9 has had no contact; the college messaged them first,
// which must not count. Institution 66 is unrelated.
func newInvEnv(t *testing.T, db *gorm.DB) *invEnv {
	t.Helper()
	tables := []string{"counselling_invitation_responses", "counselling_invitations", "users", "institution_users", "conversations", "messages", "admissions", "calendar_events"}
	for _, table := range tables {
		if err := db.Exec("DROP TABLE IF EXISTS " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
	serial := "integer primary key autoincrement"
	if db.Dialector.Name() == "postgres" {
		serial = "serial primary key"
	}
	if err := db.AutoMigrate(&CounsellingInvitation{}, &CounsellingInvitationResponse{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE users (id integer primary key, first_name text, last_name text, email text, deleted_at timestamp)`,
		`INSERT INTO users VALUES (7, 'Asha', 'Rai', 'asha@private.example', NULL), (8, 'Bina', 'KC', 'bina@private.example', NULL), (9, 'Chandra', 'Lama', 'chandra@private.example', NULL)`,
		`CREATE TABLE institution_users (id integer primary key, college_id integer, institution_name text, deleted_at timestamp)`,
		`INSERT INTO institution_users VALUES (55, 1, 'Himalayan College', NULL), (66, 2, 'Everest School', NULL)`,
		`CREATE TABLE conversations (id integer primary key, student_id integer, institution_id integer)`,
		`INSERT INTO conversations VALUES (1, 7, 55), (2, 9, 55)`,
		`CREATE TABLE messages (id integer primary key, conversation_id integer, sender_type text, sender_id integer)`,
		`INSERT INTO messages VALUES (1, 1, 'student', 7), (2, 2, 'institution', 55)`,
		`CREATE TABLE admissions (id integer primary key, user_id integer, college_id integer, deleted_at timestamp)`,
		`INSERT INTO admissions VALUES (1, 8, 1, NULL)`,
		`CREATE TABLE calendar_events (id ` + serial + `, created_at timestamp, updated_at timestamp, deleted_at timestamp, user_id integer, title text, description text, start_date timestamp, end_date timestamp, location text, link text, color text, reminder boolean, type text)`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	e := &invEnv{t: t, db: db, notes: &captureNotifier{}}
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	auth := func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	h := NewInvitationsHandler(db, e.notes)
	h.now = func() time.Time { return testNow }
	RegisterInvitationRoutes(e.router, auth, h)
	return e
}

func sqliteInvEnv(t *testing.T) *invEnv {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	return newInvEnv(t, db)
}

func (e *invEnv) do(user int, role, method, path string, body any) (int, string) {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "/api/v1"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User", fmt.Sprint(user))
	req.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func (e *invEnv) college(method, path string, body any) (int, string) {
	return e.do(55, "institution", method, "/institution/counselling-invitations"+path, body)
}
func (e *invEnv) student(id int, method, path string) (int, string) {
	return e.do(id, "student", method, "/me/counselling/invitations"+path, nil)
}

func invite(over map[string]any) map[string]any {
	b := map[string]any{"title": "Open day for CSIT", "topic": "Admission process", "date": "2026-12-22", "time": "16:00", "duration": 45, "mode": "online", "meeting_link": "https://meet.example/private", "seats": 10}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func (e *invEnv) create(over map[string]any) {
	e.t.Helper()
	if code, body := e.college("POST", "", invite(over)); code != 201 {
		e.t.Fatalf("create: %d %s", code, body)
	}
}

func (e *invEnv) events() int64 {
	var n int64
	e.db.Raw(`SELECT COUNT(*) FROM calendar_events WHERE deleted_at IS NULL`).Scan(&n)
	return n
}

func TestOnlyStudentsWhoMadeContactSeeAnOpenInvitation(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	for id, want := range map[int]bool{7: true, 8: true, 9: false} {
		code, body := e.student(id, "GET", "")
		if code != 200 || strings.Contains(body, "Open day for CSIT") != want {
			t.Errorf("student %d: code %d, sees it = %v, want %v", id, code, !want, want)
		}
	}
	if code, _ := e.student(9, "POST", "/1/accept"); code != 404 {
		t.Errorf("an ineligible student accepted: %d", code)
	}
}

func TestCannotTargetAStudentWhoMadeNoContact(t *testing.T) {
	e := sqliteInvEnv(t)
	if code, _ := e.college("POST", "", invite(map[string]any{"student_id": 9})); code != 400 {
		t.Fatalf("status %d, want 400", code)
	}
}

func TestPersonalInvitationIsVisibleToThatStudentOnly(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(map[string]any{"student_id": 7})
	if _, body := e.student(8, "GET", ""); strings.Contains(body, "Open day") {
		t.Fatalf("student 8 sees student 7's invitation: %s", body)
	}
	if code, _ := e.student(8, "POST", "/1/accept"); code != 404 {
		t.Fatalf("student 8 accepted student 7's invitation: %d", code)
	}
}

func TestLinkIsAbsentUntilAccepted(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	if _, body := e.student(7, "GET", ""); strings.Contains(body, "meet.example/private") {
		t.Fatalf("link visible before accepting: %s", body)
	}
	if code, body := e.student(7, "POST", "/1/accept"); code != 200 {
		t.Fatalf("accept: %d %s", code, body)
	}
	if _, body := e.student(7, "GET", ""); !strings.Contains(body, "meet.example/private") {
		t.Fatalf("link missing after accepting: %s", body)
	}
	e.student(7, "POST", "/1/decline")
	if _, body := e.student(7, "GET", ""); strings.Contains(body, "meet.example/private") {
		t.Fatalf("link visible after declining: %s", body)
	}
}

func TestAcceptUndoAndCalendar(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	e.student(7, "POST", "/1/accept")
	e.student(7, "POST", "/1/accept")
	if e.events() != 1 {
		t.Fatalf("accepting twice left %d calendar events", e.events())
	}
	if code, _ := e.student(7, "POST", "/1/undo"); code != 200 {
		t.Fatalf("undo: %d", code)
	}
	if e.events() != 0 {
		t.Fatalf("undo left the calendar event behind")
	}
}

func TestSeatLimit(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(map[string]any{"seats": 1})
	if code, _ := e.student(7, "POST", "/1/accept"); code != 200 {
		t.Fatalf("first seat: %d", code)
	}
	if code, _ := e.student(8, "POST", "/1/accept"); code != 409 {
		t.Fatalf("second student on a one-seat session: %d", code)
	}
}

func TestCollegeSeesResponsesWithoutContactDetails(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	e.student(7, "POST", "/1/accept")
	e.student(8, "POST", "/1/decline")
	code, body := e.college("GET", "", nil)
	if code != 200 || !strings.Contains(body, "Asha Rai") || !strings.Contains(body, "Bina KC") || strings.Contains(body, "private.example") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestEligibleStudentsListIsNamesOnly(t *testing.T) {
	e := sqliteInvEnv(t)
	code, body := e.college("GET", "/eligible-students", nil)
	if code != 200 || !strings.Contains(body, "Asha Rai") || !strings.Contains(body, "Bina KC") || strings.Contains(body, "Chandra") || strings.Contains(body, "@") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestOtherCollegeCannotSeeOrCancel(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	if _, body := e.do(66, "institution", "GET", "/institution/counselling-invitations", nil); strings.Contains(body, "Open day") {
		t.Fatalf("another college sees it: %s", body)
	}
	if code, _ := e.do(66, "institution", "POST", "/institution/counselling-invitations/1/cancel", nil); code != 404 {
		t.Fatalf("another college cancelled it: %d", code)
	}
}

func TestCancelRemovesItForStudentsAndTellsThem(t *testing.T) {
	e := sqliteInvEnv(t)
	e.create(nil)
	e.student(7, "POST", "/1/accept")
	if code, _ := e.college("POST", "/1/cancel", nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	if _, body := e.student(7, "GET", ""); strings.Contains(body, "Open day") {
		t.Fatalf("still listed: %s", body)
	}
	if e.events() != 0 {
		t.Fatalf("calendar event left behind")
	}
	if e.notes.Last == nil || e.notes.Last.EventKey != "counselling.invitation_cancelled" || len(e.notes.Last.Recipients) != 1 || e.notes.Last.Recipients[0].ID != 7 {
		t.Fatalf("notification: %+v", e.notes.Last)
	}
	assertTemplates(t, *e.notes.Last)
}

func TestInvitationValidation(t *testing.T) {
	for name, over := range map[string]map[string]any{
		"no title":                {"title": " "},
		"in the past":             {"date": "2026-12-10"},
		"bad time":                {"time": "25:99"},
		"unknown mode":            {"mode": "carrier pigeon"},
		"online without link":     {"meeting_link": ""},
		"javascript link":         {"meeting_link": "javascript:alert(1)"},
		"in person without venue": {"mode": "in_person"},
		"no seats":                {"seats": 0},
		"absurd length":           {"duration": 100000},
	} {
		t.Run(name, func(t *testing.T) {
			e := sqliteInvEnv(t)
			if code, _ := e.college("POST", "", invite(over)); code != 400 {
				t.Fatalf("status %d, want 400", code)
			}
		})
	}
}

func TestInvitationRoutesCheckAccountType(t *testing.T) {
	e := sqliteInvEnv(t)
	for _, role := range []string{"student", "scholarship_provider", "superadmin", ""} {
		if code, _ := e.do(55, role, "GET", "/institution/counselling-invitations", nil); code != 403 {
			t.Errorf("college list as %q: %d", role, code)
		}
	}
	for _, role := range []string{"institution", "scholarship_provider", ""} {
		if code, _ := e.do(7, role, "GET", "/me/counselling/invitations", nil); code != 403 {
			t.Errorf("student list as %q: %d", role, code)
		}
	}
}

func TestLastSeatUnderConcurrency(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	e := newInvEnv(t, db)
	for round := 1; round <= 15; round++ {
		e.create(map[string]any{"seats": 1})
		path := fmt.Sprintf("/%d/accept", round)
		codes := make([]int, 2)
		var wg sync.WaitGroup
		for i, id := range []int{7, 8} {
			wg.Add(1)
			go func(i, id int) {
				defer wg.Done()
				codes[i], _ = e.student(id, "POST", path)
			}(i, id)
		}
		wg.Wait()
		if codes[0]+codes[1] != 200+409 {
			t.Fatalf("round %d: statuses %v, want one 200 and one 409", round, codes)
		}
	}
}
