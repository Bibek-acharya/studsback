package invites

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const basePath = "/api/v1/referrals/invites"

type sentMail struct{ to, subject, html string }

type env struct {
	t  *testing.T
	db *gorm.DB
	r  *gin.Engine

	mu           sync.Mutex
	now          time.Time
	mails        []sentMail
	enqueueErr   error
	enqueueDelay time.Duration
	queueReady   bool
	link         string
	linkErr      error
	reqs         atomic.Int64
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; invite endpoint tests require PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	// Twice: it runs on every boot, against tables that already exist.
	for i := 0; i < 2; i++ {
		if err := EnsureSchema(db); err != nil {
			t.Fatalf("EnsureSchema run %d: %v", i+1, err)
		}
	}
	if err := db.Exec(`TRUNCATE referral_invites, referral_invite_sends, invite_suppressions RESTART IDENTITY`).Error; err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, db: db, now: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC), queueReady: true, link: "https://s.test/r/ABC"}
	svc := NewService(db, Deps{
		Link:      func(context.Context, uint) (string, error) { return e.link, e.linkErr },
		FirstName: func(context.Context, uint) (string, error) { return "Asha", nil },
		OwnEmail:  func(context.Context, uint) (string, error) { return "Me@School.test", nil },
		Enqueue: func(to, subject, html string) error {
			time.Sleep(e.enqueueDelay)
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.enqueueErr != nil {
				return e.enqueueErr
			}
			e.mails = append(e.mails, sentMail{to, subject, html})
			return nil
		},
		QueueReady:  func() bool { return e.queueReady },
		Tokens:      NewTokens([]byte("test-secret")),
		FrontendURL: "https://s.test/",
		Now: func() time.Time {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.now
		},
	})
	gin.SetMode(gin.TestMode)
	e.r = gin.New()
	if err := e.r.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	auth := func(c *gin.Context) {
		id, _ := strconv.ParseUint(c.GetHeader("X-User"), 10, 64)
		c.Set("user_id", uint(id))
		c.Set("user_role", c.GetHeader("X-Role"))
		c.Next()
	}
	RegisterRoutes(e.r, auth, NewHandler(svc))
	return e
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

type reply struct {
	code int
	body []byte
}

func (e *env) doFrom(ip string, user uint, role, method, path string, body any) reply {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			panic(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = ip + ":1234"
	req.Header.Set("X-User", strconv.Itoa(int(user)))
	req.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return reply{w.Code, w.Body.Bytes()}
}

// do uses a fresh IP per request so the per-IP limiter stays out of the way.
func (e *env) do(user uint, method, path string, body any) reply {
	n := e.reqs.Add(1)
	return e.doFrom(fmt.Sprintf("10.%d.%d.%d", n>>16&255, n>>8&255, n&255), user, "student", method, path, body)
}

func (e *env) send(user uint, note string, emails ...string) reply {
	return e.do(user, "POST", basePath, map[string]any{"emails": emails, "note": note})
}

func (e *env) resend(user, id uint) reply {
	return e.do(user, "POST", fmt.Sprintf("%s/%d/resend", basePath, id), nil)
}

func (e *env) cancel(user, id uint) reply {
	return e.do(user, "DELETE", fmt.Sprintf("%s/%d", basePath, id), nil)
}

func (e *env) sent(rep reply, want SendResult) {
	e.t.Helper()
	if rep.code != 200 {
		e.t.Fatalf("status %d body %s", rep.code, rep.body)
	}
	var out struct {
		Data SendResult `json:"data"`
	}
	if err := json.Unmarshal(rep.body, &out); err != nil {
		e.t.Fatal(err)
	}
	if want.AlreadyInvited == nil {
		want.AlreadyInvited = []string{}
	}
	if want.Invalid == nil {
		want.Invalid = []string{}
	}
	if fmt.Sprintf("%#v", out.Data) != fmt.Sprintf("%#v", want) {
		e.t.Fatalf("got %#v want %#v", out.Data, want)
	}
}

func (e *env) refused(rep reply, status int, code string) {
	e.t.Helper()
	var out struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(rep.body, &out)
	if rep.code != status || out.Code != code || out.Error == "" {
		e.t.Fatalf("got %d %s, want %d code %q", rep.code, rep.body, status, code)
	}
}

func (e *env) counts(invites, sends int64, mails int) {
	e.t.Helper()
	var i, s int64
	e.db.Model(&Invite{}).Count(&i)
	e.db.Model(&InviteSend{}).Count(&s)
	e.mu.Lock()
	m := len(e.mails)
	e.mu.Unlock()
	if i != invites || s != sends || m != mails {
		e.t.Fatalf("invites %d sends %d mails %d; want %d %d %d", i, s, m, invites, sends, mails)
	}
}

// seedSends writes n ledger rows for user at the given age.
func (e *env) seedSends(user uint, n int, age time.Duration) {
	e.t.Helper()
	for i := 0; i < n; i++ {
		if err := e.db.Create(&InviteSend{InviteID: 999999, ReferrerUserID: user, MailboxKey: "seed@seed.test", SentAt: e.now.Add(-age)}).Error; err != nil {
			e.t.Fatal(err)
		}
	}
}

func TestSendWritesInviteLedgerAndMail(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, " come join ", "Bob@X.com"), SendResult{Sent: 1})
	e.counts(1, 1, 1)
	var inv Invite
	e.db.First(&inv)
	if inv.ReferrerUserID != 1 || inv.EmailNormalized != "bob@x.com" || inv.Note != "come join" || inv.Status != StatusPending ||
		inv.SendCount != 1 || !inv.LastSentAt.Equal(e.now) || !inv.ExpiresAt.Equal(e.now.Add(InviteTTL)) {
		t.Fatalf("row %+v", inv)
	}
	m := e.mails[0]
	if m.to != "bob@x.com" || m.subject != "Asha invited you to StudSphere" ||
		!strings.Contains(m.html, "https://s.test/r/ABC") || !strings.Contains(m.html, "https://s.test/invite/opt-out?token=") ||
		!strings.Contains(m.html, "come join") {
		t.Fatalf("mail %+v", m)
	}
}

func TestDuplicatesAndInvalid(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.sent(e.send(1, "", "Bob@X.com, nope; new@x.com"), SendResult{Sent: 1, AlreadyInvited: []string{"bob@x.com"}, Invalid: []string{"nope"}})
	e.counts(2, 2, 2)
	e.db.Model(&Invite{}).Where("id = 1").Update("status", StatusJoined)
	e.advance(31 * 24 * time.Hour)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{AlreadyInvited: []string{"bob@x.com"}})
}

func TestRequestValidation(t *testing.T) {
	e := newEnv(t)
	e.refused(e.send(1, ""), 400, "no_addresses")
	e.refused(e.send(1, "", " ,; "), 400, "no_addresses")
	var eleven []string
	for i := 0; i < 11; i++ {
		eleven = append(eleven, fmt.Sprintf("p%d@x.com", i))
	}
	e.refused(e.send(1, "", eleven...), 400, "too_many")
	e.refused(e.send(1, strings.Repeat("क", 201), "a@x.com"), 400, "note_too_long")
	e.refused(e.send(1, "", "a@x.com", "me@school.TEST"), 400, "own_email")
	e.refused(e.do(1, "POST", basePath, "not an object"), 400, "invalid_request")
	e.counts(0, 0, 0)
	e.sent(e.send(1, strings.Repeat("क", 200), eleven[:10]...), SendResult{Sent: 10})
}

func TestNoteWithALinkIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	e := newEnv(t)
	for _, note := range []string{"log in at studsphere-login.com", "evil\u3002com", "https://x", "go to 10.0.0.7"} {
		e.refused(e.send(1, note, "a@x.com"), 400, "note_has_link")
	}
	e.counts(0, 0, 0)
	if len(e.mails) != 0 {
		t.Fatalf("enqueued %d mails", len(e.mails))
	}
	e.sent(e.send(1, "Join me. It helps", "a@x.com"), SendResult{Sent: 1})
}

func TestNonStudentsAreForbidden(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	for _, role := range []string{"institution", "scholarship_provider", "scholarship_provider_subuser", "unknown", ""} {
		for _, c := range []struct{ method, path string }{
			{"POST", basePath}, {"GET", basePath}, {"POST", basePath + "/1/resend"}, {"DELETE", basePath + "/1"},
		} {
			n := e.reqs.Add(1)
			rep := e.doFrom(fmt.Sprintf("11.0.0.%d", n), 1, role, c.method, c.path, map[string]any{"emails": []string{"z@x.com"}})
			e.refused(rep, 403, "forbidden")
			if strings.Contains(string(rep.body), "bob") {
				t.Fatalf("leak: %s", rep.body)
			}
		}
	}
	e.counts(1, 1, 1)
}

func TestOtherStudentsInviteIsNotFound(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	e.refused(e.resend(2, 1), 404, "not_found")
	e.refused(e.cancel(2, 1), 404, "not_found")
	e.refused(e.cancel(1, 4242), 404, "not_found")
	e.refused(e.do(1, "DELETE", basePath+"/abc", nil), 404, "not_found")
	e.counts(1, 1, 1)
	var inv Invite
	e.db.First(&inv)
	if inv.Status != StatusPending {
		t.Fatalf("status %s", inv.Status)
	}
	rep := e.do(2, "GET", basePath, nil)
	if rep.code != 200 || strings.TrimSpace(string(rep.body)) != `{"data":[]}` {
		t.Fatalf("other student's list: %d %s", rep.code, rep.body)
	}
}

func TestList(t *testing.T) {
	e := newEnv(t)
	start := e.now
	e.sent(e.send(1, "", "old@x.com"), SendResult{Sent: 1})
	e.advance(31 * 24 * time.Hour)
	e.sent(e.send(1, "", "joined@x.com"), SendResult{Sent: 1})
	e.advance(time.Hour)
	e.sent(e.send(1, "", "gone@x.com"), SendResult{Sent: 1})
	e.advance(time.Hour)
	e.sent(e.send(1, "", "fresh@x.com"), SendResult{Sent: 1})
	e.db.Model(&Invite{}).Where("id = 2").Updates(map[string]any{"status": StatusJoined, "joined_at": e.now, "joined_referral_id": 77})
	if rep := e.cancel(1, 3); rep.code != 200 || strings.TrimSpace(string(rep.body)) != `{"message":"cancelled"}` {
		t.Fatalf("cancel: %d %s", rep.code, rep.body)
	}
	rep := e.do(1, "GET", basePath, nil)
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rep.body, &out); err != nil || rep.code != 200 || len(out.Data) != 3 {
		t.Fatalf("list: %d %s (%v)", rep.code, rep.body, err)
	}
	fresh, joined, old := out.Data[0], out.Data[1], out.Data[2]
	if fresh["email"] != "fresh@x.com" || fresh["status"] != "pending" || fresh["can_resend"] != false || fresh["joined_at"] != nil || fresh["joined_referral_id"] != nil {
		t.Fatalf("fresh %v", fresh)
	}
	if joined["email"] != "joined@x.com" || joined["status"] != "joined" || joined["can_resend"] != false || joined["joined_referral_id"] != float64(77) || joined["joined_at"] == nil {
		t.Fatalf("joined %v", joined)
	}
	if old["status"] != "expired" || old["can_resend"] != false || old["created_at"] != start.Format(time.RFC3339) || old["last_sent_at"] != start.Format(time.RFC3339) {
		t.Fatalf("old %v", old)
	}
	for _, k := range []string{"id", "email", "status", "created_at", "last_sent_at", "can_resend", "joined_at", "joined_referral_id"} {
		if _, ok := fresh[k]; !ok {
			t.Errorf("missing key %s", k)
		}
	}
	if len(fresh) != 8 {
		t.Errorf("unexpected keys in %v", fresh)
	}
}

func TestDailyLimit(t *testing.T) {
	e := newEnv(t)
	for batch := 0; batch < 2; batch++ {
		var addrs []string
		for i := 0; i < 10; i++ {
			addrs = append(addrs, fmt.Sprintf("p%d-%d@x.com", batch, i))
		}
		e.sent(e.send(1, "", addrs...), SendResult{Sent: 10})
	}
	e.advance(time.Hour)
	rep := e.send(1, "", "over@x.com")
	e.refused(rep, 429, "daily_limit")
	var out struct {
		RetryAfter int `json:"retry_after"`
	}
	_ = json.Unmarshal(rep.body, &out)
	if out.RetryAfter != 23*3600 {
		t.Fatalf("retry_after %d, want %d", out.RetryAfter, 23*3600)
	}
	e.counts(20, 20, 20)
	// another student is unaffected
	e.sent(e.send(2, "", "over@x.com"), SendResult{Sent: 1})
	// the window rolls
	e.advance(23*time.Hour + time.Second)
	e.sent(e.send(1, "", "over@x.com"), SendResult{Sent: 1})
}

func TestAddressesBeyondQuotaFail(t *testing.T) {
	e := newEnv(t)
	e.seedSends(1, 18, time.Hour)
	e.sent(e.send(1, "", "a@x.com", "b@x.com", "c@x.com", "d@x.com"), SendResult{Sent: 2, Failed: 2})
	e.counts(2, 20, 2)
}

func TestMonthlyLimit(t *testing.T) {
	e := newEnv(t)
	e.seedSends(1, 100, 10*24*time.Hour)
	rep := e.send(1, "", "over@x.com")
	e.refused(rep, 429, "monthly_limit")
	var out struct {
		RetryAfter int `json:"retry_after"`
	}
	_ = json.Unmarshal(rep.body, &out)
	if out.RetryAfter != 20*24*3600 {
		t.Fatalf("retry_after %d", out.RetryAfter)
	}
	e.counts(0, 100, 0)
}

func TestResendRespectsLimit(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	e.seedSends(1, 20, time.Hour)
	e.refused(e.resend(1, 1), 429, "daily_limit")
	e.counts(1, 21, 1)
}

func TestCancelThenReinviteStillCounts(t *testing.T) {
	e := newEnv(t)
	e.seedSends(1, 98, 10*24*time.Hour)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	if rep := e.cancel(1, 1); rep.code != 200 {
		t.Fatalf("cancel: %d %s", rep.code, rep.body)
	}
	e.advance(25 * time.Hour)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.counts(2, 100, 2)
	if rep := e.cancel(1, 2); rep.code != 200 {
		t.Fatalf("cancel: %d %s", rep.code, rep.body)
	}
	e.advance(25 * time.Hour)
	e.refused(e.send(1, "", "bob@x.com"), 429, "monthly_limit")
}

func TestImmediateReinviteAfterCancelSendsNothing(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	for i := 0; i < 5; i++ {
		if rep := e.cancel(1, 1); i == 0 && rep.code != 200 {
			t.Fatalf("cancel: %d %s", rep.code, rep.body)
		}
		e.sent(e.send(1, "", "bob@x.com"), SendResult{AlreadyInvited: []string{"bob@x.com"}})
	}
	e.advance(23 * time.Hour)
	e.sent(e.send(1, "", "bob+again@x.com"), SendResult{AlreadyInvited: []string{"bob+again@x.com"}})
	e.counts(1, 1, 1)
}

func TestFourthSendThroughCancelCyclesSendsNothing(t *testing.T) {
	e := newEnv(t)
	for i := uint(1); i <= 3; i++ {
		e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
		if rep := e.cancel(1, i); rep.code != 200 {
			t.Fatalf("cancel %d: %d %s", i, rep.code, rep.body)
		}
		e.advance(25 * time.Hour)
	}
	e.sent(e.send(1, "", "bob@x.com"), SendResult{AlreadyInvited: []string{"bob@x.com"}})
	e.counts(3, 3, 3)
	// once the sends have aged out of the 30 days the address is open again
	e.advance(31 * 24 * time.Hour)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
}

func TestResendCountsSendsOfCancelledRows(t *testing.T) {
	e := newEnv(t)
	for i := uint(1); i <= 2; i++ {
		e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
		if rep := e.cancel(1, i); rep.code != 200 {
			t.Fatalf("cancel %d: %d %s", i, rep.code, rep.body)
		}
		e.advance(25 * time.Hour)
	}
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	rep := e.do(1, "GET", basePath, nil)
	if !strings.Contains(string(rep.body), `"can_resend":false`) {
		t.Fatalf("list offers a resend that would be refused: %s", rep.body)
	}
	e.refused(e.resend(1, 3), 409, "max_sends")
	e.counts(3, 3, 3)
}

func TestSubAddressesAreOneMailboxForAlreadyInvited(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "victim@gmail.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	e.sent(e.send(1, "", "victim+1@gmail.com", "v.ictim@googlemail.com"),
		SendResult{AlreadyInvited: []string{"victim+1@gmail.com", "v.ictim@googlemail.com"}})
	e.counts(1, 1, 1)
	e.sent(e.send(1, "", "vic.tim@x.com", "victim@x.com"), SendResult{Sent: 2})
}

func TestUniqueIndexIsOnMailboxKey(t *testing.T) {
	e := newEnv(t)
	row := func(addr string) error {
		return e.db.Create(&Invite{ReferrerUserID: 1, EmailNormalized: addr, MailboxKey: MailboxKey(addr), Status: StatusPending}).Error
	}
	if err := row("victim@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if err := row("v.ictim+2@googlemail.com"); err == nil {
		t.Fatal("a second non-cancelled row for the same mailbox was accepted")
	}
}

func TestSuppressionCoversSubAddresses(t *testing.T) {
	e := newEnv(t)
	e.db.Create(&Suppression{EmailHash: NewTokens([]byte("test-secret")).EmailHash("victim@gmail.com")})
	e.sent(e.send(1, "", "victim+1@gmail.com"), SendResult{Skipped: 1})
	e.sent(e.send(2, "", "v.ictim@googlemail.com"), SendResult{Skipped: 1})
	e.counts(0, 0, 0)
	e.sent(e.send(3, "", "v.ictim@x.com"), SendResult{Sent: 1})
}

func TestOptOutTokenSignsTheMailboxHash(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "v.ictim+tag@googlemail.com"), SendResult{Sent: 1})
	m := e.mails[0]
	if m.to != "v.ictim+tag@googlemail.com" {
		t.Fatalf("delivered to %q, want the typed address", m.to)
	}
	_, rest, _ := strings.Cut(m.html, "token=")
	token, _, _ := strings.Cut(rest, `"`)
	tk := NewTokens([]byte("test-secret"))
	if hash, ok := tk.Verify(token, e.now); !ok || hash != tk.EmailHash("victim@gmail.com") {
		t.Fatalf("token %q carries %q, %v", token, hash, ok)
	}
	if rep := e.do(1, "GET", basePath, nil); !strings.Contains(string(rep.body), `"email":"v.ictim+tag@googlemail.com"`) {
		t.Fatalf("list does not show the typed address: %s", rep.body)
	}
}

func TestPerMailboxCapAcrossReferrers(t *testing.T) {
	e := newEnv(t)
	for u := uint(1); u <= 5; u++ {
		e.sent(e.send(u, "", fmt.Sprintf("victim+%d@gmail.com", u)), SendResult{Sent: 1})
	}
	e.sent(e.send(6, "", "victim@gmail.com"), SendResult{Skipped: 1})
	e.counts(5, 5, 5)
	// a resend over the cap looks like any resend and mails nothing
	e.advance(25 * time.Hour)
	rep := e.resend(1, 1)
	var out struct {
		Data InviteView `json:"data"`
	}
	if err := json.Unmarshal(rep.body, &out); err != nil || rep.code != 200 || !out.Data.LastSentAt.Equal(e.now) || out.Data.CanResend {
		t.Fatalf("resend: %d %s", rep.code, rep.body)
	}
	e.counts(5, 6, 5)
	// another mailbox is unaffected
	e.sent(e.send(6, "", "someone@else.test"), SendResult{Sent: 1})
	// the window rolls, and the unmailed resend did not extend it
	e.advance(29*24*time.Hour + time.Second)
	e.sent(e.send(7, "", "victim@gmail.com"), SendResult{Sent: 1})
}

func TestResendsCountTowardThePerMailboxCap(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	if rep := e.resend(1, 1); rep.code != 200 {
		t.Fatalf("resend: %d %s", rep.code, rep.body)
	}
	for u := uint(2); u <= 4; u++ {
		e.sent(e.send(u, "", "bob@x.com"), SendResult{Sent: 1})
	}
	e.sent(e.send(5, "", "bob@x.com"), SendResult{Skipped: 1})
}

func TestConcurrentSendsAtThePerMailboxCap(t *testing.T) {
	e := newEnv(t)
	for u := uint(1); u <= 4; u++ {
		e.sent(e.send(u, "", "victim@gmail.com"), SendResult{Sent: 1})
	}
	// Hold every mail in the queue call long enough for unserialised
	// transactions to overlap.
	e.enqueueDelay = 30 * time.Millisecond
	var wg sync.WaitGroup
	start := make(chan struct{})
	for u := uint(10); u < 18; u++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if rep := e.send(u, "", fmt.Sprintf("victim+%d@gmail.com", u)); rep.code != 200 {
				t.Errorf("user %d: %d %s", u, rep.code, rep.body)
			}
		}()
	}
	close(start)
	wg.Wait()
	e.counts(5, 5, 5)
}

func TestResendCooldownAndMaxSends(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "the note", "bob@x.com"), SendResult{Sent: 1})
	e.advance(23 * time.Hour)
	e.refused(e.resend(1, 1), 409, "cooldown")
	e.counts(1, 1, 1)
	e.advance(2 * time.Hour)
	rep := e.resend(1, 1)
	var out struct {
		Data InviteView `json:"data"`
	}
	if err := json.Unmarshal(rep.body, &out); err != nil || rep.code != 200 {
		t.Fatalf("resend: %d %s", rep.code, rep.body)
	}
	if out.Data.ID != 1 || out.Data.Email != "bob@x.com" || out.Data.CanResend || !out.Data.LastSentAt.Equal(e.now) {
		t.Fatalf("resend body %s", rep.body)
	}
	e.counts(1, 2, 2)
	if !strings.Contains(e.mails[1].html, "the note") {
		t.Fatal("resend dropped the note")
	}
	e.advance(25 * time.Hour)
	if rep := e.resend(1, 1); rep.code != 200 {
		t.Fatalf("third send: %d %s", rep.code, rep.body)
	}
	e.advance(25 * time.Hour)
	e.refused(e.resend(1, 1), 409, "max_sends")
	e.counts(1, 3, 3)
}

func TestNotPending(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com", "amy@x.com"), SendResult{Sent: 2})
	if rep := e.cancel(1, 1); rep.code != 200 {
		t.Fatalf("cancel: %d %s", rep.code, rep.body)
	}
	e.db.Model(&Invite{}).Where("id = 2").Update("status", StatusJoined)
	e.advance(25 * time.Hour)
	for _, id := range []uint{1, 2} {
		e.refused(e.resend(1, id), 409, "not_pending")
		e.refused(e.cancel(1, id), 409, "not_pending")
	}
	e.counts(2, 2, 2)
}

func TestExpiry(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(31 * 24 * time.Hour)
	e.refused(e.resend(1, 1), 409, "expired")
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.counts(2, 2, 2)
	var rows []Invite
	e.db.Order("id").Find(&rows)
	if rows[0].Status != StatusCancelled || rows[1].Status != StatusPending {
		t.Fatalf("statuses %s %s", rows[0].Status, rows[1].Status)
	}
}

func TestSuppressedSend(t *testing.T) {
	e := newEnv(t)
	e.db.Create(&Suppression{EmailHash: NewTokens([]byte("test-secret")).EmailHash("bob@x.com")})
	e.sent(e.send(1, "", "Bob@x.com"), SendResult{Skipped: 1})
	e.counts(0, 0, 0)
}

func TestSuppressedResendLooksLikeAResend(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.db.Create(&Suppression{EmailHash: NewTokens([]byte("test-secret")).EmailHash("bob@x.com")})
	e.advance(25 * time.Hour)
	rep := e.resend(1, 1)
	var out struct {
		Data InviteView `json:"data"`
	}
	if err := json.Unmarshal(rep.body, &out); err != nil || rep.code != 200 || !out.Data.LastSentAt.Equal(e.now) || out.Data.CanResend {
		t.Fatalf("resend: %d %s", rep.code, rep.body)
	}
	e.counts(1, 2, 1)
}

func TestEnqueueErrorRollsBack(t *testing.T) {
	e := newEnv(t)
	e.enqueueErr = errors.New("redis down")
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Failed: 1})
	e.counts(0, 0, 0)

	// and on an expired row, the cancellation of the old row rolls back too
	e.enqueueErr = nil
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(31 * 24 * time.Hour)
	e.enqueueErr = errors.New("redis down")
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Failed: 1})
	e.counts(1, 1, 1)
	var inv Invite
	e.db.First(&inv)
	if inv.Status != StatusPending {
		t.Fatalf("old row is %s", inv.Status)
	}
}

func TestResendEnqueueErrorRollsBack(t *testing.T) {
	e := newEnv(t)
	e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
	e.advance(25 * time.Hour)
	e.enqueueErr = errors.New("redis down")
	e.refused(e.resend(1, 1), 503, "unavailable")
	e.counts(1, 1, 1)
}

func TestUnavailable(t *testing.T) {
	for name, breakIt := range map[string]func(*env){
		"queue":      func(e *env) { e.queueReady = false },
		"no link":    func(e *env) { e.link = "" },
		"link error": func(e *env) { e.linkErr = errors.New("db") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.sent(e.send(1, "", "bob@x.com"), SendResult{Sent: 1})
			e.advance(25 * time.Hour)
			breakIt(e)
			e.refused(e.send(1, "", "amy@x.com"), 503, "unavailable")
			e.refused(e.resend(1, 1), 503, "unavailable")
			e.counts(1, 1, 1)
		})
	}
}

func TestConcurrentSendsAtTheLimit(t *testing.T) {
	e := newEnv(t)
	e.seedSends(1, 19, time.Hour)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			e.send(1, "", fmt.Sprintf("race%d@x.com", i))
		}()
	}
	close(start)
	wg.Wait()
	e.counts(1, 20, 1)
}

func TestPerIPLimitOnSendingRoutes(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 30; i++ {
		path := basePath
		if i%2 == 1 {
			path += "/999/resend"
		}
		if rep := e.doFrom("9.9.9.9", 1, "student", "POST", path, map[string]any{}); rep.code == 429 {
			t.Fatalf("limited at request %d", i+1)
		}
	}
	for _, path := range []string{basePath, basePath + "/999/resend"} {
		if rep := e.doFrom("9.9.9.9", 1, "student", "POST", path, map[string]any{}); rep.code != 429 {
			t.Fatalf("%s: request 31 got %d", path, rep.code)
		}
	}
	if rep := e.doFrom("9.9.9.9", 1, "student", "GET", basePath, nil); rep.code != 200 {
		t.Fatalf("list is limited: %d", rep.code)
	}
}

func TestRoutesNotRegisteredWithoutSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tokens := range []*Tokens{nil, NewTokens(nil)} {
		r := gin.New()
		RegisterRoutes(r, func(c *gin.Context) {}, NewHandler(NewService(nil, Deps{Tokens: tokens})))
		if len(r.Routes()) != 0 {
			t.Fatalf("routes registered without a secret: %v", r.Routes())
		}
	}
}

func TestNoAddressOrNoteInLogs(t *testing.T) {
	e := newEnv(t)
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	e.enqueueErr = errors.New("boom for bob@private.test about sekrit-note")
	e.sent(e.send(1, "sekrit-note", "bob@private.test"), SendResult{Failed: 1})
	if strings.Contains(buf.String(), "bob@private.test") || strings.Contains(buf.String(), "sekrit-note") {
		t.Fatalf("log leaked: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "invites:") {
		t.Fatalf("failure was not logged at all: %q", buf.String())
	}
}
