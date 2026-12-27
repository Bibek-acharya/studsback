package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// A header missing here fails in the browser only: the preflight answers 204 and
// the real request is never sent.
func TestPreflightAllowsTheUnlockHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware())
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/coins/unlock", nil)
	req.Header.Set("Origin", "https://studsphere.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	allowed := w.Header().Get("Access-Control-Allow-Headers")
	for _, header := range []string{"Authorization", "Content-Type", "Idempotency-Key"} {
		if !strings.Contains(allowed, header) {
			t.Errorf("preflight does not allow %s: %q", header, allowed)
		}
	}
}
