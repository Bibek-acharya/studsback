package counselling

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
)

type sessEnv struct {
	t      *testing.T
	db     *gorm.DB
	router *gin.Engine
	notes  *captureNotifier
}

// Thursday 17 December 2026, noon in Kathmandu.
var testNow = time.Date(2026, 12, 17, 6, 15, 0, 0, time.UTC)

func newSessEnv(t *testing.T) *sessEnv {
	t.Helper()
	db := testDBCounselling(t)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	for _, ddl := range []string{
		`CREATE TABLE users (id integer primary key, first_name text, last_name text, email text, deleted_at datetime)`,
		`INSERT INTO users VALUES (7, 'Asha', 'Rai', 'asha@example.test', NULL), (8, 'Bina', 'KC', 'bina@example.test', NULL)`,
		`CREATE TABLE calendar_events (id integer primary key autoincrement, created_at datetime, updated_at datetime, deleted_at datetime, user_id integer, title text, description text, start_date datetime, end_date datetime, location text, link text, color text, reminder numeric, type text)`,
		`CREATE TABLE institution_users (id integer primary key, institution_name text)`,
		`INSERT INTO institution_users VALUES (55, 'Himalayan College')`,
		`CREATE TABLE institution_counselling_sessions (id integer primary key, institution_id integer, title text, scheduled_at datetime, booked_seats integer, deleted_at datetime)`,
		`INSERT INTO institution_counselling_sessions VALUES (3, 55, 'BSc CSIT open day', '2026-12-22 09:15:00', 2, NULL)`,
		`CREATE TABLE institution_counselling_bookings (id integer primary key, created_at datetime, updated_at datetime, deleted_at datetime, session_id integer, user_id integer, status text, notes text, session_mode text, meeting_link text, interested_course text)`,
		`INSERT INTO institution_counselling_bookings VALUES (31, '2026-12-16', '2026-12-16', NULL, 3, 7, 'pending', 'fees?', 'online', 'https://meet.example/secret', 'CSIT')`,
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("%s: %v", ddl, err)
		}
	}
	e := &sessEnv{t: t, db: db, notes: &captureNotifier{Audience: []notification.Ref{{Type: "user", ID: 1}}}}
	gin.SetMode(gin.TestMode)
	e.router = gin.New()
	auth := func(c *gin.Context) {
		var id uint
		fmt.Sscan(c.GetHeader("X-User"), &id)
		c.Set("user_id", id)
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	h := NewSessionsHandler(db, e.notes)
	h.now = func() time.Time { return testNow }
	RegisterSessionRoutes(e.router, auth, h)
	return e
}

func (e *sessEnv) do(user int, role, method, path string, body any) (int, map[string]any) {
	e.t.Helper()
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
	data, _ := out["data"].(map[string]any)
	return w.Code, data
}

func (e *sessEnv) student(method, path string, body any) (int, map[string]any) {
	return e.do(7, "student", method, "/me/counselling"+path, body)
}
func (e *sessEnv) staff(method, path string, body any) (int, map[string]any) {
	return e.do(1, "superadmin", method, "/admin/counselling/bookings"+path, body)
}

func booking(over map[string]any) map[string]any {
	b := map[string]any{"topic": "Choosing a course", "mode": "online", "date": "2026-12-20", "time": "11:00", "notes": "I want help picking", "phone": ""}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func (e *sessEnv) book() string {
	e.t.Helper()
	code, data := e.student("POST", "/sessions", booking(nil))
	if code != 201 {
		e.t.Fatalf("book: %d", code)
	}
	return fmt.Sprintf("/%v", data["id"])
}

func (e *sessEnv) events() int64 {
	var n int64
	e.db.Raw(`SELECT COUNT(*) FROM calendar_events WHERE deleted_at IS NULL`).Scan(&n)
	return n
}

func (e *sessEnv) sessions() map[string]map[string]any {
	e.t.Helper()
	_, data := e.student("GET", "/sessions", nil)
	out := map[string]map[string]any{}
	list, _ := data["sessions"].([]any)
	for _, s := range list {
		m := s.(map[string]any)
		out[fmt.Sprintf("%v/%v", m["source"], m["id"])] = m
	}
	return out
}

func TestBookingValidation(t *testing.T) {
	for name, over := range map[string]map[string]any{
		"today":               {"date": "2026-12-17"},
		"past":                {"date": "2026-12-10"},
		"saturday":            {"date": "2026-12-19"},
		"not a date":          {"date": "soon"},
		"off-slot time":       {"time": "11:30"},
		"after hours":         {"time": "19:00"},
		"unknown mode":        {"mode": "telepathy"},
		"no topic":            {"topic": "   "},
		"phone without phone": {"mode": "phone"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSessEnv(t)
			if code, _ := e.student("POST", "/sessions", booking(over)); code != 400 {
				t.Fatalf("status %d, want 400", code)
			}
		})
	}
}

func TestSameSlotTwice(t *testing.T) {
	e := newSessEnv(t)
	e.book()
	if code, _ := e.student("POST", "/sessions", booking(nil)); code != 409 {
		t.Fatalf("status %d, want 409", code)
	}
}

func TestListShowsOwnPlatformAndCollegeSessions(t *testing.T) {
	e := newSessEnv(t)
	e.book()
	e.do(8, "student", "POST", "/me/counselling/sessions", booking(nil))
	got := e.sessions()
	if len(got) != 2 {
		t.Fatalf("%d sessions: %v", len(got), got)
	}
	p, c := got["platform/1"], got["college/31"]
	if p["status"] != "pending" || p["can_reschedule"] != true || p["upcoming"] != true {
		t.Errorf("platform: %v", p)
	}
	if c["college"] != "Himalayan College" || c["can_reschedule"] != false || c["can_cancel"] != true || c["date"] != "2026-12-22" || c["time"] != "15:00" {
		t.Errorf("college: %v", c)
	}
	if c["meeting_link"] != "" {
		t.Errorf("an unconfirmed college booking exposed its link: %v", c["meeting_link"])
	}
}

func TestConfirmShowsTheLinkAndAddsACalendarEvent(t *testing.T) {
	e := newSessEnv(t)
	id := e.book()
	if code, _ := e.staff("POST", id+"/confirm", map[string]any{"meeting_link": "https://meet.example/abc"}); code != 200 {
		t.Fatalf("confirm: %d", code)
	}
	if s := e.sessions()["platform"+id]; s["status"] != "confirmed" || s["meeting_link"] != "https://meet.example/abc" {
		t.Fatalf("after confirm: %v", s)
	}
	if e.events() != 1 {
		t.Fatalf("calendar events: %d", e.events())
	}
	if e.notes.Last == nil || e.notes.Last.EventKey != notification.EventCounsellingBookingConfirmed || e.notes.Last.Recipients[0] != (notification.Ref{Type: "user", ID: 7}) {
		t.Fatalf("notification: %+v", e.notes.Last)
	}
	assertTemplates(t, *e.notes.Last)
}

func TestConfirmValidation(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"online without a link": {},
		"javascript link":       {"meeting_link": "javascript:alert(1)"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSessEnv(t)
			id := e.book()
			if code, _ := e.staff("POST", id+"/confirm", body); code != 400 {
				t.Fatalf("status %d, want 400", code)
			}
		})
	}
	e := newSessEnv(t)
	_, data := e.student("POST", "/sessions", booking(map[string]any{"mode": "in_person"}))
	if code, _ := e.staff("POST", fmt.Sprintf("/%v/confirm", data["id"]), map[string]any{}); code != 400 {
		t.Fatalf("in person without a venue: %d", code)
	}
}

func TestRescheduleResetsConfirmation(t *testing.T) {
	e := newSessEnv(t)
	id := e.book()
	e.staff("POST", id+"/confirm", map[string]any{"meeting_link": "https://meet.example/abc"})
	if code, _ := e.student("PUT", "/sessions"+id, booking(map[string]any{"date": "2026-12-21", "time": "14:00"})); code != 200 {
		t.Fatalf("reschedule: %d", code)
	}
	s := e.sessions()["platform"+id]
	if s["status"] != "pending" || s["meeting_link"] != "" || s["date"] != "2026-12-21" || s["time"] != "14:00" {
		t.Fatalf("after reschedule: %v", s)
	}
	if e.events() != 0 {
		t.Fatalf("the old calendar event is still there")
	}
}

func TestCancelRemovesTheCalendarEvent(t *testing.T) {
	e := newSessEnv(t)
	id := e.book()
	e.staff("POST", id+"/confirm", map[string]any{"meeting_link": "https://meet.example/abc"})
	if code, _ := e.student("POST", "/sessions"+id+"/cancel", map[string]any{"reason": "exam clash"}); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	s := e.sessions()["platform"+id]
	if s["status"] != "cancelled" || s["upcoming"] != false || s["meeting_link"] != "" || e.events() != 0 {
		t.Fatalf("after cancel: %v, events %d", s, e.events())
	}
}

func TestIllegalTransitions(t *testing.T) {
	link := map[string]any{"meeting_link": "https://meet.example/abc"}
	e := newSessEnv(t)
	id := e.book()
	check := func(label string, want int, code int) {
		t.Helper()
		if code != want {
			t.Fatalf("%s: %d, want %d", label, code, want)
		}
	}
	c, _ := e.staff("POST", id+"/complete", map[string]any{})
	check("complete while pending", 409, c)
	c, _ = e.student("POST", "/sessions"+id+"/rating", map[string]any{"rating": 5})
	check("rate while pending", 409, c)
	c, _ = e.staff("POST", id+"/confirm", link)
	check("confirm", 200, c)
	c, _ = e.staff("POST", id+"/decline", map[string]any{})
	check("decline once confirmed", 409, c)
	c, _ = e.staff("POST", id+"/complete", map[string]any{"notes": "Shortlist three colleges."})
	check("complete", 200, c)
	c, _ = e.student("POST", "/sessions"+id+"/cancel", map[string]any{})
	check("cancel once completed", 409, c)
	c, _ = e.student("PUT", "/sessions"+id, booking(map[string]any{"date": "2026-12-21"}))
	check("reschedule once completed", 409, c)
	c, _ = e.student("POST", "/sessions"+id+"/rating", map[string]any{"rating": 6})
	check("six stars", 400, c)
	c, _ = e.student("POST", "/sessions"+id+"/rating", map[string]any{"rating": 4})
	check("four stars", 200, c)
	s := e.sessions()["platform"+id]
	if s["rating"] != float64(4) || s["staff_notes"] != "Shortlist three colleges." {
		t.Fatalf("after completion: %v", s)
	}
}

func TestDecline(t *testing.T) {
	e := newSessEnv(t)
	id := e.book()
	if code, _ := e.staff("POST", id+"/decline", map[string]any{"reason": "No slots that week"}); code != 200 {
		t.Fatalf("decline: %d", code)
	}
	if s := e.sessions()["platform"+id]; s["status"] != "declined" || s["decline_reason"] != "No slots that week" {
		t.Fatalf("after decline: %v", s)
	}
	assertTemplates(t, *e.notes.Last)
}

func TestSomeoneElsesSession(t *testing.T) {
	e := newSessEnv(t)
	id := e.book()
	for _, c := range []struct{ method, path string }{{"PUT", id}, {"POST", id + "/cancel"}, {"POST", id + "/rating"}} {
		code, _ := e.do(8, "student", c.method, "/me/counselling/sessions"+c.path, booking(map[string]any{"rating": 5}))
		if code != 404 {
			t.Errorf("%s %s by another student: %d", c.method, c.path, code)
		}
	}
	if code, _ := e.do(8, "student", "POST", "/me/counselling/college-bookings/31/cancel", nil); code != 404 {
		t.Errorf("another student cancelling a college booking: %d", code)
	}
}

func TestCancelCollegeBooking(t *testing.T) {
	e := newSessEnv(t)
	if code, _ := e.student("POST", "/college-bookings/31/cancel", nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	var seats int
	e.db.Raw(`SELECT booked_seats FROM institution_counselling_sessions WHERE id = 3`).Scan(&seats)
	if seats != 1 {
		t.Fatalf("booked_seats %d, want 1", seats)
	}
	if code, _ := e.student("POST", "/college-bookings/31/cancel", nil); code != 409 {
		t.Fatalf("second cancel: %d", code)
	}
}

func TestSessionRoutesCheckAccountType(t *testing.T) {
	e := newSessEnv(t)
	for _, role := range []string{"institution", "scholarship_provider", ""} {
		if code, _ := e.do(7, role, "GET", "/me/counselling/sessions", nil); code != 403 {
			t.Errorf("student list as %q: %d", role, code)
		}
	}
	for _, role := range []string{"student", "institution", "scholarship_provider", ""} {
		if code, _ := e.do(7, role, "GET", "/admin/counselling/bookings", nil); code != 403 {
			t.Errorf("staff list as %q: %d", role, code)
		}
	}
}

func TestStaffList(t *testing.T) {
	e := newSessEnv(t)
	e.book()
	_, data := e.staff("GET", "?status=pending", nil)
	list, _ := data["bookings"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["student_name"] != "Asha Rai" {
		t.Fatalf("staff list: %v", data)
	}
	_, data = e.staff("GET", "?status=completed", nil)
	if list, _ := data["bookings"].([]any); len(list) != 0 {
		t.Fatalf("status filter ignored: %v", data)
	}
}
