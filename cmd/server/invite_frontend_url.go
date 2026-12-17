package main

import (
	"net"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// inviteFrontendUsable reports whether invite mail may link to frontendURL. In
// release mode an empty or loopback host (the config default is localhost)
// would send strangers dead signup and opt-out links.
func inviteFrontendUsable(ginMode, frontendURL string) bool {
	if ginMode != gin.ReleaseMode {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(frontendURL))
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || (!ip.IsLoopback() && !ip.IsUnspecified())
}
