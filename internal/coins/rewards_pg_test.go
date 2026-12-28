//go:build coinsintegration

package coins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"studsphere/backend/internal/studyresources"

	"github.com/gin-gonic/gin"
)

// The coins page end to end: check in, summary, redeem, watch and verify against
// the real ledger.
func TestRewardRoutes(t *testing.T) {
	db := openGateSchema(t)
	if err := db.AutoMigrate(RewardModels()...); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	ledger := NewLedger(NewRepository(db), NewConfigStore(newFakeSettings()))
	api := NewRewardsAPI(ledger)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRewardRoutes(r, func(c *gin.Context) { c.Set("user_id", uint(41)) }, func(c *gin.Context) {}, api)

	call := func(method, path, body, key string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/coins"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out.Data
	}
	summary := func() map[string]any {
		t.Helper()
		code, data := call("GET", "/summary", "", "")
		if code != http.StatusOK {
			t.Fatalf("summary: %d", code)
		}
		return data
	}

	if code, _ := call("POST", "/redeem", `{"reward":"paper_bundle"}`, "broke"); code != http.StatusPaymentRequired {
		t.Fatalf("redeem with no coins: %d", code)
	}

	for range 2 {
		if code, _ := call("POST", "/check-in", "", ""); code != http.StatusOK {
			t.Fatalf("check-in: %d", code)
		}
	}
	if got := summary()["earned_total"]; got != float64(5) {
		t.Fatalf("two check-ins in a day earned %v, want 5", got)
	}

	// Pending verification, approved twice, pays once.
	v := StudentVerification{UserID: 41, FileName: "id.pdf", FileURL: "/uploads/private/x.pdf", Status: verifyPending}
	if err := db.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		req := httptest.NewRequest("POST", "/api/v1/admin/coins/verifications/1", strings.NewReader(`{"approve":true}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("approve: %d %s", w.Code, w.Body)
		}
	}
	if got := summary()["earned_total"]; got != float64(35) {
		t.Fatalf("earned=%v want 35", got)
	}

	for range 2 {
		if code, _ := call("POST", "/redeem", `{"reward":"paper_bundle"}`, "one"); code != http.StatusOK {
			t.Fatalf("redeem: %d", code)
		}
	}
	data := summary()
	if data["spent_total"] != float64(25) || len(data["redemptions"].([]any)) != 1 {
		t.Fatalf("a retried redeem must charge once: %v", data)
	}

	lecture := studyresources.StudyResource{Title: "Waves", ResourceType: "Video Lecture", IsPublished: true}
	if err := db.Create(&lecture).Error; err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	api.earner.now = func() time.Time { return clock }
	var coins any
	for range 8 { // 7 gaps of 10s cover 90% of a 70s lecture
		code, beat := call("POST", "/videos/1/heartbeat", `{"duration":70}`, "")
		if code != http.StatusOK {
			t.Fatalf("heartbeat: %d", code)
		}
		if beat["coins"] != float64(0) {
			coins = beat["coins"]
		}
		clock = clock.Add(10 * time.Second)
	}
	if coins != float64(8) {
		t.Fatalf("watching the whole lecture paid %v, want 8", coins)
	}
}
