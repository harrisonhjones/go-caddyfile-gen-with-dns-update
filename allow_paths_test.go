// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSiteAllowPathsJSONDecoding(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "send",
		"external": true,
		"addr": "192.168.0.123:1443",
		"allow-paths": ["/download/*", "/api/download/*"]
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	want := []string{"/download/*", "/api/download/*"}
	if !reflect.DeepEqual(site.AllowPaths, want) {
		t.Errorf("allow-paths = %v, want %v", site.AllowPaths, want)
	}
}

func TestCaddyfileAllowPathsAbortsEverythingElse(t *testing.T) {
	got := renderCaddyfileForTest(t, []Site{{
		Subdomain:  "send",
		External:   true,
		Addr:       "192.168.0.123:1443",
		AllowPaths: []string{"/download/*", "/api/download/*"},
	}})

	wantParts := []string{
		"@send-not-allowed-paths {",
		"host send.5058cl.hhj.me",
		"not path /download/* /api/download/*",
		"handle @send-not-allowed-paths {",
	}
	for _, part := range wantParts {
		if !strings.Contains(got, part) {
			t.Errorf("generated Caddyfile is missing %q\n%s", part, got)
		}
	}

	allowAt := strings.Index(got, "@send-not-allowed-paths {")
	proxyAt := strings.Index(got, "reverse_proxy 192.168.0.123:1443")
	if allowAt == -1 || proxyAt == -1 || allowAt > proxyAt {
		t.Fatalf("allow-path handler must appear before the proxy handler\n%s", got)
	}
}

func TestCaddyfileAllowPathsOmittedWhenUnset(t *testing.T) {
	got := renderCaddyfileForTest(t, []Site{{
		Subdomain: "app",
		External:  true,
		Addr:      "192.168.0.123:8080",
	}})
	if strings.Contains(got, "not-allowed-paths") {
		t.Errorf("allow-path matcher emitted for a site without allow-paths\n%s", got)
	}
}

func TestCaddyfileAllowPathsInsideMtlsBlock(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{
		Subdomain:  "secure",
		External:   true,
		Addr:       "10.0.0.6:8443",
		Mtls:       true,
		AllowPaths: []string{"/ok/*"},
	}}

	got := renderMtlsTestCaddyfile(t, cfg)

	blockAt := strings.Index(got, "\nsecure.5058cl.hhj.me {")
	if blockAt == -1 {
		t.Fatalf("could not find the mTLS site block\n%s", got)
	}
	block := got[blockAt:]
	if !strings.Contains(block, "not path /ok/*") {
		t.Errorf("mTLS block is missing the allow-path matcher\n%s", block)
	}
	if strings.Index(block, "not-allowed-paths") > strings.Index(block, "reverse_proxy") {
		t.Errorf("allow-path handler must appear before the proxy handler\n%s", block)
	}
}

func TestCaddyfileHasNoUnusedInternalMatcher(t *testing.T) {
	got := renderCaddyfileForTest(t, []Site{{Subdomain: "app", Addr: "192.168.0.123:8080"}})
	if strings.Contains(got, "@internal remote_ip") {
		t.Errorf("unused @internal matcher is still emitted\n%s", got)
	}
}

func TestCaddyfileHomeHandlersOnlyInWildcardWithoutHomeMtls(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"}}

	// Without home-mtls the apex is part of the wildcard block and needs its handlers.
	got := renderMtlsTestCaddyfile(t, cfg)
	if !strings.Contains(got, "@home-external {") || !strings.Contains(got, "@home host 5058cl.hhj.me") {
		t.Errorf("apex handlers missing from wildcard block without home-mtls\n%s", got)
	}

	// With home-mtls the wildcard block no longer covers the apex, so its apex handlers are dead.
	cfg.HomeMtls = true
	got = renderMtlsTestCaddyfile(t, cfg)
	homeAt := strings.Index(got, "\n5058cl.hhj.me {")
	if homeAt == -1 {
		t.Fatalf("could not find the home mTLS block\n%s", got)
	}
	wildcard := got[:homeAt]
	if strings.Contains(wildcard, "@home") {
		t.Errorf("wildcard block still contains apex handlers with home-mtls\n%s", wildcard)
	}
	if !strings.Contains(got[homeAt:], "@home host 5058cl.hhj.me") {
		t.Errorf("home mTLS block lost its handler\n%s", got[homeAt:])
	}
}
