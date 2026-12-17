package studentdashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"studsphere/backend/internal/notification"
)

type recordingNotifier struct {
	notification.Notifier
	sent []notification.NotifyRequest
}

func (r *recordingNotifier) Notify(_ context.Context, req notification.NotifyRequest) error {
	r.sent = append(r.sent, req)
	return nil
}

type appsEnv struct {
	t        *testing.T
	db       *gorm.DB
	router   *gin.Engine
	notifier *recordingNotifier
}

func newAppsEnv(t *testing.T) *appsEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	for _, ddl := range []string{
		`CREATE TABLE colleges (id integer primary key, name text)`,
		`CREATE TABLE institution_users (id integer primary key, college_id integer, status text, deleted_at datetime)`,
		`CREATE TABLE admissions (id integer primary key, created_at datetime, deleted_at datetime, user_id integer, college_id integer, program_name text, program_level text, statement text, documents text, status text)`,
		`CREATE TABLE scholarships (id integer primary key, title text, provider text)`,
		`CREATE TABLE scholarship_applications (id integer primary key, created_at datetime, deleted_at datetime, user_id integer, scholarship_id integer, personal_statement text, documents text, roll_number text, status text)`,
		`CREATE TABLE scholarship_payments (id integer primary key, application_id integer, status text)`,
		`INSERT INTO colleges VALUES (1, 'Himalayan College'), (2, 'Everest School')`,
		`INSERT INTO institution_users VALUES (55, 1, 'approved', NULL)`,
		`INSERT INTO scholarships VALUES (9, 'Merit Grant', 'StudSphere Trust')`,
		`INSERT INTO admissions VALUES (142, '2026-12-10 10:00:00', NULL, 7, 1, 'BSc CSIT', 'Bachelor', 'I like code', '{"Transcript":"/uploads/t.pdf"}', 'under_review')`,
		`INSERT INTO admissions VALUES (143, '2026-12-01 10:00:00', NULL, 7, 2, 'BBA', 'Bachelor', '', NULL, 'approved')`,
		`INSERT INTO admissions VALUES (144, '2026-12-11 10:00:00', NULL, 8, 1, 'Not mine', 'Bachelor', '', NULL, 'pending')`,
		`INSERT INTO admissions VALUES (145, '2026-12-11 10:00:00', '2026-12-12 10:00:00', 7, 1, 'Deleted', 'Bachelor', '', NULL, 'pending')`,
		`INSERT INTO scholarship_applications VALUES (187, '2026-12-15 10:00:00', NULL, 7, 9, 'I need this', '[{"name":"Citizenship","url":"/uploads/c.jpg"}]', 'PS-00012', 'pending')`,
		`INSERT INTO scholarship_payments VALUES (1, 187, 'completed')`,
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("%s: %v", ddl, err)
		}
	}
	e := &appsEnv{t: t, db: db, notifier: &recordingNotifier{}}
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	auth := func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	RegisterApplicationRoutes(e.router, auth, NewApplicationsHandler(db, e.notifier))
	return e
}

func (e *appsEnv) do(user int, role, method, path string) (int, []map[string]any) {
	req := httptest.NewRequest(method, "/api/v1/me/applications"+path, nil)
	req.Header.Set("X-User", fmt.Sprint(user))
	req.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	var out struct {
		Data struct {
			Applications []map[string]any `json:"applications"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Data.Applications
}

func TestListsBothKindsNewestFirst(t *testing.T) {
	e := newAppsEnv(t)
	code, apps := e.do(7, "student", "GET", "")
	if code != 200 || len(apps) != 3 {
		t.Fatalf("code %d, %d applications: %v", code, len(apps), apps)
	}
	got := ""
	for _, a := range apps {
		got += fmt.Sprintf("%v:%v:%v ", a["kind"], a["title"], a["stage"])
	}
	if got != "scholarship:Merit Grant:0 college:BSc CSIT:1 college:BBA:3 " {
		t.Fatalf("got %q", got)
	}
	sch, csit, bba := apps[0], apps[1], apps[2]
	if sch["organisation"] != "StudSphere Trust" || sch["paid"] != true || sch["reference"] != "PS-00012" || sch["institution_id"] != nil {
		t.Errorf("scholarship: %v", sch)
	}
	if fmt.Sprint(sch["documents"]) != "[map[label:Citizenship url:/uploads/c.jpg]]" {
		t.Errorf("array documents: %v", sch["documents"])
	}
	if csit["institution_id"] != float64(55) || csit["statement"] != "I like code" || csit["can_withdraw"] != true || fmt.Sprint(csit["documents"]) != "[map[label:Transcript url:/uploads/t.pdf]]" {
		t.Errorf("csit: %v", csit)
	}
	if bba["institution_id"] != nil || bba["can_withdraw"] != false || bba["reference"] != "APP-143" {
		t.Errorf("bba: %v", bba)
	}
}

func TestApplicationStageTable(t *testing.T) {
	for status, want := range map[string]int{"pending": 0, "submitted": 0, "under_review": 1, "shortlisted": 2, "waitlisted": 2, "interview": 2, "approved": 3, "accepted": 3, "rejected": 3, "withdrawn": 0, "something_new": 0} {
		if got := applicationStage(status); got != want {
			t.Errorf("%s: stage %d, want %d", status, got, want)
		}
	}
}

func TestWithdraw(t *testing.T) {
	cases := []struct {
		name       string
		user       int
		role, path string
		want       int
	}{
		{"own open college application", 7, "student", "/college/142/withdraw", 200},
		{"own open scholarship application", 7, "student", "/scholarship/187/withdraw", 200},
		{"already decided", 7, "student", "/college/143/withdraw", 409},
		{"someone else's", 7, "student", "/college/144/withdraw", 404},
		{"deleted", 7, "student", "/college/145/withdraw", 404},
		{"unknown kind", 7, "student", "/job/142/withdraw", 404},
		{"institution with the same id", 7, "institution", "/college/142/withdraw", 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newAppsEnv(t)
			if code, _ := e.do(c.user, c.role, "POST", c.path); code != c.want {
				t.Fatalf("status %d, want %d", code, c.want)
			}
		})
	}
}

func TestWithdrawKeepsTheRowAndTellsTheCollege(t *testing.T) {
	e := newAppsEnv(t)
	e.do(7, "student", "POST", "/college/142/withdraw")
	var status string
	e.db.Raw(`SELECT status FROM admissions WHERE id = 142`).Scan(&status)
	if status != "withdrawn" {
		t.Fatalf("status %q", status)
	}
	if len(e.notifier.sent) != 1 || e.notifier.sent[0].EventKey != notification.EventApplicationWithdrawn || e.notifier.sent[0].Recipients[0] != (notification.Ref{Type: "institution", ID: 55}) {
		t.Fatalf("notifications: %+v", e.notifier.sent)
	}
	if code, _ := e.do(7, "student", "POST", "/college/142/withdraw"); code != 409 {
		t.Fatalf("second withdraw: %d", code)
	}
}
