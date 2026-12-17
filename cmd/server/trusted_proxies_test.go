package main

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestClientIPHonoursTrustedProxies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name, env, remote, xff, want string
	}{
		{"direct caller cannot spoof", "", "203.0.113.9:4000", "1.2.3.4", "203.0.113.9"},
		{"direct caller without header", "", "203.0.113.9:4000", "", "203.0.113.9"},
		{"proxy on the docker network", "", "10.0.1.5:4000", "198.51.100.7", "198.51.100.7"},
		{"proxy on localhost", "", "127.0.0.1:4000", "198.51.100.7", "198.51.100.7"},
		{"proxy on ipv6 loopback", "", "[::1]:4000", "198.51.100.7", "198.51.100.7"},
		{"spoofed entry in front of the real one", "", "172.18.0.2:4000", "1.2.3.4, 198.51.100.7", "198.51.100.7"},
		{"trust nobody", "none", "10.0.1.5:4000", "198.51.100.7", "10.0.1.5"},
		{"explicit list trusts its range", "203.0.113.0/24, 10.0.0.0/8", "203.0.113.9:4000", "198.51.100.7", "198.51.100.7"},
		{"explicit list replaces the default", "203.0.113.0/24", "10.0.1.5:4000", "198.51.100.7", "10.0.1.5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := gin.New()
			if err := configureTrustedProxies(r, c.env); err != nil {
				t.Fatal(err)
			}
			var got string
			r.GET("/", func(ctx *gin.Context) { got = ctx.ClientIP() })
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = c.remote
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			r.ServeHTTP(httptest.NewRecorder(), req)
			if got != c.want {
				t.Fatalf("ClientIP = %q, want %q", got, c.want)
			}
		})
	}
}

func TestInvalidTrustedProxiesIsAnError(t *testing.T) {
	if err := configureTrustedProxies(gin.New(), "not-an-address"); err == nil {
		t.Fatal("expected an error")
	}
}

// Reading the header directly bypasses the trusted-proxy list, so the client
// address must always come from gin's ClientIP().
func TestNoHandlerReadsForwardedForDirectly(t *testing.T) {
	for _, root := range []string{"../../internal", "."} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, needle := range []string{`GetHeader("X-Forwarded-For")`, `GetHeader("X-Real-IP")`, `Header.Get("X-Forwarded-For")`} {
				if strings.Contains(string(src), needle) {
					t.Errorf("%s reads %s; use c.ClientIP()", path, needle)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
