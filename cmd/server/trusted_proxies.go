package main

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// defaultTrustedProxies covers a reverse proxy on the same host or on a private
// network, which is how the service is deployed (Traefik on a Docker network).
var defaultTrustedProxies = []string{
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7",
}

// configureTrustedProxies decides whose X-Forwarded-For is believed. Gin
// believes everyone's by default, which lets any caller choose the address
// that per-IP rate limits see.
//
// raw is TRUSTED_PROXIES: empty for the default, "none" to trust no proxy, or a
// comma-separated list of addresses or CIDRs that replaces the default.
func configureTrustedProxies(r *gin.Engine, raw string) error {
	switch raw = strings.TrimSpace(raw); {
	case raw == "":
		return r.SetTrustedProxies(defaultTrustedProxies)
	case strings.EqualFold(raw, "none"):
		return r.SetTrustedProxies(nil)
	}
	var proxies []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	return r.SetTrustedProxies(proxies)
}
