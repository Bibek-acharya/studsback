package superadmincalendar

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"studsphere/backend/internal/notification"
)

type capture struct {
	notification.Notifier
	sent []notification.NotifyRequest
}

func (c *capture) Notify(_ context.Context, r notification.NotifyRequest) error {
	c.sent = append(c.sent, r)
	return nil
}

func TestCalendar(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&Event{}); err != nil {
		t.Fatal(err)
	}
	notes := &capture{}
	h := NewHandler(db, notes)
	h.now = func() time.Time { return time.Date(2026, 12, 23, 9, 30, 0, 0, time.UTC) }
	gin.SetMode(gin.TestMode)
	r := gin.New()
	user := uint(1)
	h.RegisterRoutes(r, func(c *gin.Context) { c.Set("user_id", user) }, func(*gin.Context) {})

	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/superadmin/calendar/events"+path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	body := func(typ, end string) string {
		return fmt.Sprintf(`{"title":"Board meeting","type":%q,"start_date":"2026-12-23T10:00:00Z","end_date":%q,"reminder_minutes":60}`, typ, end)
	}

	if code, out := do("POST", "", body("Meeting", "2026-12-23T11:00:00Z")); code != 201 {
		t.Fatalf("create: %d %s", code, out)
	}
	for _, bad := range []string{body("Party", "2026-12-23T11:00:00Z"), body("Meeting", "2026-12-23T09:00:00Z")} {
		if code, _ := do("POST", "", bad); code != 400 {
			t.Errorf("accepted %s", bad)
		}
	}

	user = 2 // another superadmin sees and changes nothing of user 1's
	if _, out := do("GET", "", ""); strings.Contains(out, "Board meeting") {
		t.Errorf("leaked: %s", out)
	}
	for _, c := range [][2]string{{"PUT", "/1"}, {"PATCH", "/1/done"}, {"DELETE", "/1"}} {
		if code, _ := do(c[0], c[1], `{"done":true}`); code != 404 {
			t.Errorf("%s %s by another user: %d", c[0], c[1], code)
		}
	}

	for range 2 {
		if _, err := h.SendDueReminders(); err != nil {
			t.Fatal(err)
		}
	}
	if len(notes.sent) != 1 || notes.sent[0].Recipients[0].ID != 1 || notes.sent[0].Link != "/superadmin/dashboard" {
		t.Fatalf("reminders: %+v", notes.sent)
	}

	user = 1
	if code, out := do("PATCH", "/1/done", `{"done":true}`); code != 200 || !strings.Contains(out, `"done":true`) {
		t.Fatalf("done: %d %s", code, out)
	}
	if code, _ := do("DELETE", "/1", ""); code != 200 {
		t.Fatalf("delete: %d", code)
	}
}
