package invites

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

const optOutPath = "/api/v1/invites/opt-out"

func (e *env) optOut(ip string, body any) reply {
	return e.doFrom(ip, 0, "", http.MethodPost, optOutPath, body)
}

func (e *env) suppressions() int64 {
	e.t.Helper()
	var n int64
	if err := e.db.Model(&Suppression{}).Count(&n).Error; err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestOptOutSuppressesTheMailbox(t *testing.T) {
	e := newEnv(t)
	tokens := NewTokens([]byte("test-secret"))
	token := tokens.Sign(tokens.EmailHash(MailboxKey("friend@example.com")), e.now)

	for i := 0; i < 2; i++ {
		rep := e.optOut("192.0.2.1", map[string]string{"token": token})
		if rep.code != 200 || string(rep.body) != `{"message":"unsubscribed"}` {
			t.Fatalf("attempt %d: got %d %s", i+1, rep.code, rep.body)
		}
		if n := e.suppressions(); n != 1 {
			t.Fatalf("attempt %d: %d suppression rows, want 1", i+1, n)
		}
	}
	e.sent(e.send(1, "", "friend+tag@example.com"), SendResult{Skipped: 1})
}

func TestOptOutRefusesBadTokens(t *testing.T) {
	e := newEnv(t)
	hash := NewTokens([]byte("test-secret")).EmailHash("friend@example.com")
	for name, body := range map[string]any{
		"garbage":      map[string]string{"token": "garbage"},
		"empty":        map[string]string{"token": ""},
		"missing":      map[string]string{},
		"not json":     "a string",
		"wrong type":   map[string]int{"token": 7},
		"expired":      map[string]string{"token": NewTokens([]byte("test-secret")).Sign(hash, e.now.Add(-TokenTTL-time.Hour))},
		"other secret": map[string]string{"token": NewTokens([]byte("other")).Sign(hash, e.now)},
	} {
		t.Run(name, func(t *testing.T) {
			e.t = t
			e.refused(e.optOut("192.0.2.1", body), 400, "invalid_token")
		})
	}
	e.t = t
	if n := e.suppressions(); n != 0 {
		t.Fatalf("%d suppression rows, want 0", n)
	}
}

func TestOptOutHasNoGetRoute(t *testing.T) {
	e := newEnv(t)
	tokens := NewTokens([]byte("test-secret"))
	rep := e.doFrom("192.0.2.1", 0, "", http.MethodGet, optOutPath+"?token="+tokens.Sign(tokens.EmailHash("a@b.co"), e.now), nil)
	if rep.code != 404 && rep.code != 405 {
		t.Fatalf("GET: got %d, want 404 or 405", rep.code)
	}
	if n := e.suppressions(); n != 0 {
		t.Fatalf("GET wrote %d suppression rows", n)
	}
}

func TestOptOutIsRateLimitedPerIP(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < optOutPerIPHourly; i++ {
		if rep := e.optOut("192.0.2.1", map[string]string{"token": fmt.Sprint(i)}); rep.code != 400 {
			t.Fatalf("request %d: got %d", i+1, rep.code)
		}
	}
	if rep := e.optOut("192.0.2.1", map[string]string{"token": "x"}); rep.code != 429 {
		t.Fatalf("over the limit: got %d, want 429", rep.code)
	}
	if rep := e.optOut("192.0.2.2", map[string]string{"token": "x"}); rep.code != 400 {
		t.Fatalf("another IP: got %d, want 400", rep.code)
	}
}
