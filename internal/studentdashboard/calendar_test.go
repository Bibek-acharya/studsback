package studentdashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"studsphere/backend/internal/notification"
)

var calNow = time.Date(2026, 12, 21, 4, 0, 0, 0, time.UTC)

type calEnv struct {
	db     *gorm.DB
	router *gin.Engine
	notes  *captureNotifier
	svc    *Service
}

func newCalEnv(t *testing.T) *calEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&CalendarEvent{}, &StudyClass{}); err != nil {
		t.Fatal(err)
	}
	e := &calEnv{db: db, notes: &captureNotifier{}}
	e.svc = NewService(NewRepository(db), e.notes)
	e.svc.now = func() time.Time { return calNow }
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	auth := func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	RegisterRoutes(e.router, auth, func(c *gin.Context) { c.Next() }, NewHandler(e.svc))
	return e
}

func (e *calEnv) do(user int, role, method, path string, body any) (int, map[string]any) {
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
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (e *calEnv) as(user int, method, path string, body any) (int, map[string]any) {
	return e.do(user, "student", method, path, body)
}

func (e *calEnv) data(out map[string]any) map[string]any {
	d, _ := out["data"].(map[string]any)
	return d
}

func ev(over map[string]any) map[string]any {
	b := map[string]any{"title": "Physics revision", "type": "Task", "start_date": "2026-12-23T10:00:00Z", "end_date": "2026-12-23T11:30:00Z", "location": "Library", "description": "Chapters 3-5", "reminder_minutes": 60}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func TestCalendarRoutesRefuseOtherAccountTypes(t *testing.T) {
	e := newCalEnv(t)
	for _, role := range []string{"institution", "scholarship_provider", ""} {
		for _, c := range []struct{ method, path string }{{"GET", "/calendar/events"}, {"POST", "/calendar/events"}, {"PUT", "/calendar/events/1"}, {"DELETE", "/calendar/events/1"}, {"GET", "/bookmarks"}, {"GET", "/invites"}} {
			if code, _ := e.do(7, role, c.method, c.path, ev(nil)); code != 403 {
				t.Errorf("%s %s as %q: %d", c.method, c.path, role, code)
			}
		}
	}
}

func TestNormalizeEventType(t *testing.T) {
	for in, want := range map[string]string{"": "Event", "event": "Event", "EVENT": "Event", "meeting": "Event", "task": "Task", " Task ": "Task", "counselling": "Counselling", "Counselling": "Counselling", "admission": "Admission", "entrance": "Entrance", "scholarship": "Scholarship", "nonsense": "Event"} {
		if got := NormalizeEventType(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestCreateRoundTrip(t *testing.T) {
	e := newCalEnv(t)
	d := createT(e, t, map[string]any{"type": "task", "all_day": false})
	if d["type"] != "Task" || d["title"] != "Physics revision" || d["location"] != "Library" || d["description"] != "Chapters 3-5" || d["reminder_minutes"] != float64(60) || d["done"] != false || d["all_day"] != false || d["reminder"] != true {
		t.Fatalf("created: %v", d)
	}
}

func TestCreateValidation(t *testing.T) {
	for name, over := range map[string]map[string]any{
		"blank title":         {"title": "   "},
		"long title":          {"title": strings.Repeat("a", 101)},
		"long notes":          {"description": strings.Repeat("a", 1001)},
		"long location":       {"location": strings.Repeat("a", 301)},
		"no start":            {"start_date": ""},
		"bad start":           {"start_date": "tomorrow"},
		"end before start":    {"end_date": "2026-12-23T09:00:00Z"},
		"end equals start":    {"end_date": "2026-12-23T10:00:00Z"},
		"bad reminder":        {"reminder_minutes": 7},
		"javascript link":     {"link": "javascript:alert(1)"},
		"too far in the past": {"start_date": "1999-01-01T10:00:00Z", "end_date": "1999-01-01T11:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCalEnv(t)
			if code, _ := e.as(7, "POST", "/calendar/events", ev(over)); code != 400 {
				t.Fatalf("status %d, want 400", code)
			}
		})
	}
}

func TestAllDayNeedsNoEnd(t *testing.T) {
	e := newCalEnv(t)
	code, out := e.as(7, "POST", "/calendar/events", ev(map[string]any{"all_day": true, "end_date": ""}))
	if code != 201 || e.data(out)["all_day"] != true {
		t.Fatalf("%d %v", code, out)
	}
}

func TestLegacyReminderBoolStillWorks(t *testing.T) {
	e := newCalEnv(t)
	body := ev(map[string]any{"reminder": true})
	delete(body, "reminder_minutes")
	code, out := e.as(7, "POST", "/calendar/events", body)
	if code != 201 || e.data(out)["reminder_minutes"] != float64(60) {
		t.Fatalf("%d %v", code, out)
	}
}

func TestUpdateCanClearFields(t *testing.T) {
	e := newCalEnv(t)
	d := createT(e, t, nil)
	path := fmt.Sprintf("/calendar/events/%v", d["id"])
	code, out := e.as(7, "PUT", path, map[string]any{"location": "", "description": "", "reminder_minutes": 0})
	got := e.data(out)
	if code != 200 || got["location"] != "" || got["description"] != "" || got["reminder_minutes"] != float64(0) || got["reminder"] != false || got["title"] != "Physics revision" {
		t.Fatalf("%d %v", code, out)
	}
}

func TestUpdateValidatesAndKeepsTheOldValuesOnFailure(t *testing.T) {
	e := newCalEnv(t)
	d := createT(e, t, nil)
	path := fmt.Sprintf("/calendar/events/%v", d["id"])
	if code, _ := e.as(7, "PUT", path, map[string]any{"end_date": "2026-12-23T09:00:00Z"}); code != 400 {
		t.Fatalf("end before start: %d", code)
	}
	if code, _ := e.as(7, "PUT", path, map[string]any{"title": ""}); code != 400 {
		t.Fatalf("blank title: %d", code)
	}
	_, out := e.as(7, "GET", path, nil)
	if e.data(out)["title"] != "Physics revision" || e.data(out)["end_date"] != "2026-12-23T11:30:00Z" {
		t.Fatalf("changed despite the error: %v", out)
	}
}

func TestOnlyTheOwnerCanTouchAnEvent(t *testing.T) {
	e := newCalEnv(t)
	d := createT(e, t, nil)
	path := fmt.Sprintf("/calendar/events/%v", d["id"])
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if code, _ := e.as(8, method, path, map[string]any{"title": "stolen"}); code != 404 {
			t.Errorf("%s by another student: %d", method, code)
		}
	}
	if code, _ := e.as(7, "GET", path, nil); code != 200 {
		t.Fatalf("owner lost it: %d", code)
	}
}

func TestDoneToggle(t *testing.T) {
	e := newCalEnv(t)
	d := createT(e, t, nil)
	path := fmt.Sprintf("/calendar/events/%v", d["id"])
	_, out := e.as(7, "PUT", path, map[string]any{"done": true})
	if e.data(out)["done"] != true {
		t.Fatalf("%v", out)
	}
	_, out = e.as(7, "PUT", path, map[string]any{"done": false})
	if e.data(out)["done"] != false {
		t.Fatalf("%v", out)
	}
}

func TestListWindowAndLegacyTypes(t *testing.T) {
	e := newCalEnv(t)
	createT(e, t, map[string]any{"title": "in window"})
	e.db.Create(&CalendarEvent{UserID: 7, Title: "legacy", Type: "counselling", StartDate: calNow.AddDate(0, 0, 3), EndDate: calNow.AddDate(0, 0, 3).Add(time.Hour)})
	e.db.Create(&CalendarEvent{UserID: 7, Title: "ancient", Type: "event", StartDate: calNow.AddDate(-3, 0, 0), EndDate: calNow.AddDate(-3, 0, 0).Add(time.Hour)})
	e.db.Create(&CalendarEvent{UserID: 8, Title: "someone else's", Type: "event", StartDate: calNow.AddDate(0, 0, 1), EndDate: calNow.AddDate(0, 0, 1).Add(time.Hour)})
	_, out := e.as(7, "GET", "/calendar/events", nil)
	titles := map[string]string{}
	for _, x := range out["data"].([]any) {
		m := x.(map[string]any)
		titles[m["title"].(string)] = m["type"].(string)
	}
	if len(titles) != 2 || titles["in window"] != "Task" || titles["legacy"] != "Counselling" {
		t.Fatalf("default window: %v", titles)
	}
	_, out = e.as(7, "GET", "/calendar/events?from=2020-01-01&to=2030-01-01", nil)
	if n := len(out["data"].([]any)); n != 3 {
		t.Fatalf("explicit window returned %d, want 3", n)
	}
	if code, _ := e.as(7, "GET", "/calendar/events?from=garbage", nil); code != 400 {
		t.Fatalf("bad from: %d", code)
	}
}

func TestNullListIsAnEmptyArray(t *testing.T) {
	e := newCalEnv(t)
	_, out := e.as(7, "GET", "/calendar/events", nil)
	if list, ok := out["data"].([]any); !ok || len(list) != 0 {
		t.Fatalf("data = %v", out["data"])
	}
}

func remindersFor(e *calEnv) int { return len(e.notes.Calls) }

func TestReminderFiresOnceWhenDue(t *testing.T) {
	e := newCalEnv(t)
	start := calNow.Add(90 * time.Minute)
	d := createT(e, t, map[string]any{"start_date": start.Format(time.RFC3339), "end_date": start.Add(time.Hour).Format(time.RFC3339), "reminder_minutes": 60})
	_ = d
	if n, err := e.svc.SendDueReminders(); err != nil || n != 0 || remindersFor(e) != 0 {
		t.Fatalf("early: n=%d err=%v calls=%d", n, err, remindersFor(e))
	}
	e.svc.now = func() time.Time { return calNow.Add(31 * time.Minute) }
	if n, err := e.svc.SendDueReminders(); err != nil || n != 1 {
		t.Fatalf("due: n=%d err=%v", n, err)
	}
	if n, _ := e.svc.SendDueReminders(); n != 0 || remindersFor(e) != 1 {
		t.Fatalf("second pass sent again: calls=%d", remindersFor(e))
	}
	req := e.notes.Last
	if req.EventKey != notification.EventCalendarReminder || req.Recipients[0] != (notification.Ref{Type: "user", ID: 7}) {
		t.Fatalf("notification: %+v", req)
	}
	def := notification.Registry[req.EventKey]
	if _, err := notification.ResolveTemplate(def.BodyTpl, req.Data); err != nil {
		t.Fatalf("body template: %v", err)
	}
}

func TestReminderSkipsDoneNoReminderAndStaleEvents(t *testing.T) {
	e := newCalEnv(t)
	soon := calNow.Add(30 * time.Minute)
	f := func(over map[string]any) {
		over["start_date"] = soon.Format(time.RFC3339)
		over["end_date"] = soon.Add(time.Hour).Format(time.RFC3339)
		createT(e, t, over)
	}
	f(map[string]any{"title": "no reminder", "reminder_minutes": 0})
	f(map[string]any{"title": "done"})
	e.db.Model(&CalendarEvent{}).Where("title = ?", "done").Update("done", true)
	e.db.Create(&CalendarEvent{UserID: 7, Title: "long gone", Type: "Event", StartDate: calNow.Add(-48 * time.Hour), EndDate: calNow.Add(-47 * time.Hour), ReminderMinutes: 60})
	if n, _ := e.svc.SendDueReminders(); n != 0 {
		t.Fatalf("sent %d", n)
	}
}

func TestEditingTheTimeRearmsTheReminder(t *testing.T) {
	e := newCalEnv(t)
	soon := calNow.Add(30 * time.Minute)
	d := createT(e, t, map[string]any{"start_date": soon.Format(time.RFC3339), "end_date": soon.Add(time.Hour).Format(time.RFC3339)})
	e.svc.SendDueReminders()
	if remindersFor(e) != 1 {
		t.Fatalf("setup: %d", remindersFor(e))
	}
	later := calNow.Add(3 * time.Hour)
	path := fmt.Sprintf("/calendar/events/%v", d["id"])
	if code, _ := e.as(7, "PUT", path, map[string]any{"start_date": later.Format(time.RFC3339), "end_date": later.Add(time.Hour).Format(time.RFC3339)}); code != 200 {
		t.Fatalf("update: %d", code)
	}
	e.svc.now = func() time.Time { return later.Add(-30 * time.Minute) }
	if n, _ := e.svc.SendDueReminders(); n != 1 {
		t.Fatalf("not re-armed: %d", n)
	}
}

func TestAllDayReminderCountsFromTheStartOfTheDay(t *testing.T) {
	e := newCalEnv(t)
	day := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	createT(e, t, map[string]any{"title": "Form closes", "all_day": true, "start_date": day.Format(time.RFC3339), "end_date": "", "reminder_minutes": 1440})
	e.svc.now = func() time.Time { return day.Add(-23 * time.Hour) }
	if n, _ := e.svc.SendDueReminders(); n != 1 {
		t.Fatalf("sent %d", n)
	}
}

func TestOnlyOnePassClaimsAReminder(t *testing.T) {
	e := newCalEnv(t)
	soon := calNow.Add(30 * time.Minute)
	createT(e, t, map[string]any{"start_date": soon.Format(time.RFC3339), "end_date": soon.Add(time.Hour).Format(time.RFC3339)})
	total := 0
	for i := 0; i < 4; i++ {
		n, _ := e.svc.SendDueReminders()
		total += n
	}
	if total != 1 || remindersFor(e) != 1 {
		t.Fatalf("claimed %d times, %d notifications", total, remindersFor(e))
	}
}

func createT(e *calEnv, t *testing.T, over map[string]any) map[string]any {
	t.Helper()
	code, out := e.as(7, "POST", "/calendar/events", ev(over))
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	return e.data(out)
}
