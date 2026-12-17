package auth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"studsphere/backend/internal/shared/config"
)

type fakeGoogle struct{ userinfo string }

func (f fakeGoogle) RoundTrip(r *http.Request) (*http.Response, error) {
	body := f.userinfo
	if !strings.Contains(r.URL.Path, "userinfo") {
		body = `{"access_token":"t","token_type":"Bearer","expires_in":3600}`
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func TestGoogleCallbacksRefuseUnverifiedEmail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevConfig, prevTransport := config.AppConfig, http.DefaultTransport
	config.AppConfig = &config.Config{FrontendURL: "http://front.test", GoogleClientID: "id", GoogleClientSecret: "secret"}
	t.Cleanup(func() { config.AppConfig, http.DefaultTransport = prevConfig, prevTransport })

	// The handler has no service: reaching the login-or-register call panics,
	// so a clean redirect proves the request was refused before it.
	h := &Handler{}
	callbacks := map[string]gin.HandlerFunc{
		"student":     h.GoogleCallback,
		"institution": h.InstitutionGoogleCallback,
		"provider":    h.ScholarshipProviderGoogleCallback,
	}
	userinfos := map[string]string{
		"false":       `{"id":"g1","email":"victim@example.com","verified_email":false,"name":"X"}`,
		"missing":     `{"id":"g1","email":"victim@example.com","name":"X"}`,
		"empty email": `{"id":"g1","email":"","verified_email":true,"name":"X"}`,
	}
	for who, callback := range callbacks {
		for name, info := range userinfos {
			t.Run(who+"/"+name, func(t *testing.T) {
				http.DefaultTransport = fakeGoogle{userinfo: info}
				state, err := generateOAuthState("")
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("GET", "/callback?code=abc&state="+url.QueryEscape(state), nil)
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("callback went on to sign the user in (%v)", r)
					}
				}()
				callback(c)
				loc, _ := url.QueryUnescape(w.Header().Get("Location"))
				if !strings.Contains(loc, "/login?error=") || !strings.Contains(loc, "not verified") {
					t.Fatalf("expected a 'not verified' error redirect, got %q", loc)
				}
				if strings.Contains(loc, "token=") {
					t.Fatalf("a token was issued: %q", loc)
				}
			})
		}
	}
}
