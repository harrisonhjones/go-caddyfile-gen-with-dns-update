// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"
)

type testCaddyfileData struct {
	Domain       string
	InternalCIDR string
	CertFile     string
	KeyFile      string
	WebRoot      string
	MtlsCA       string
	Sites        []Site
	MtlsSites    []Site
	HomeMtls     bool
}

func renderCaddyfileForTest(t *testing.T, sites []Site) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "Caddyfile")
	data := testCaddyfileData{
		Domain:       "5058cl.hhj.me",
		InternalCIDR: "192.168.0.0/24",
		CertFile:     "/etc/caddy/cert.pem",
		KeyFile:      "/etc/caddy/key.pem",
		WebRoot:      "/var/www",
		Sites:        sites,
	}
	for _, site := range sites {
		if site.Mtls && (site.Proxy == nil || *site.Proxy) {
			data.MtlsSites = append(data.MtlsSites, site)
		}
	}
	funcs := template.FuncMap{
		"not":   func(b bool) bool { return !b },
		"proxy": func(s Site) bool { return s.Proxy == nil || *s.Proxy },
	}

	if err := generate(caddyfileTmpl, dest, funcs, data); err != nil {
		t.Fatalf("generate Caddyfile: %v", err)
	}
	contents, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read generated Caddyfile: %v", err)
	}
	return string(contents)
}

func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func TestCaddyfileRestrictsInternalPathsToInternalClients(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "send",
		"external": true,
		"addr": "192.168.0.123:1443",
		"internal-paths": ["/", "/login", "/api/ws", "/api/upload"]
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	got := normalizeWhitespace(renderCaddyfileForTest(t, []Site{site}))
	wantRestriction := normalizeWhitespace(`
		@send-internal-paths-external {
			host send.5058cl.hhj.me
			path / /login /api/ws /api/upload
			not remote_ip 192.168.0.0/24
		}
		handle @send-internal-paths-external {
			abort
		}
	`)

	if !strings.Contains(got, wantRestriction) {
		t.Errorf("generated Caddyfile is missing the internal-path restriction\nwant block: %s\ngot:\n%s", wantRestriction, got)
	}

	restrictionAt := strings.Index(got, "@send-internal-paths-external")
	proxyAt := strings.Index(got, "handle @send {")
	if restrictionAt == -1 || proxyAt == -1 || restrictionAt > proxyAt {
		t.Errorf("internal-path restriction must appear before the site's proxy handler\ngot:\n%s", got)
	}
}

func TestCaddyfileOmitsInternalPathRestrictionWhenNoPathsConfigured(t *testing.T) {
	site := Site{
		Subdomain: "public",
		External:  true,
		Addr:      "192.168.0.123:8080",
	}

	got := normalizeWhitespace(renderCaddyfileForTest(t, []Site{site}))

	if strings.Contains(got, "internal-paths") || strings.Contains(got, " path ") {
		t.Errorf("site without internal paths should not have a path restriction\ngot:\n%s", got)
	}
}
