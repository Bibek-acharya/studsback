package scholarship

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestApplicantApplicationRoutesRefuseOtherAccountTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	routes := []struct{ method, path string }{
		{"GET", "/api/v1/scholarships/my-applications"},
		{"GET", "/api/v1/scholarships/applications/1"},
		{"PUT", "/api/v1/scholarships/applications/1"},
		{"DELETE", "/api/v1/scholarships/applications/1"},
	}
	for _, role := range []string{"institution", "scholarship_provider"} {
		for _, rt := range routes {
			t.Run(role+" "+rt.method+" "+rt.path, func(t *testing.T) {
				r := gin.New()
				// The handler has no service, so getting past the gate panics.
				reached := false
				r.Use(func(c *gin.Context) {
					defer func() {
						if recover() != nil {
							reached = true
							c.AbortWithStatus(http.StatusInternalServerError)
						}
					}()
					c.Next()
				})
				auth := func(c *gin.Context) {
					c.Set("user_id", uint(7))
					c.Set("user_role", role)
					c.Next()
				}

				RegisterRoutes(r, auth, &Handler{})
				req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(`{}`))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				if reached || w.Code != http.StatusForbidden {
					t.Fatalf("reached handler = %v, status %d; want 403 before the handler", reached, w.Code)
				}
			})
		}
	}
}
