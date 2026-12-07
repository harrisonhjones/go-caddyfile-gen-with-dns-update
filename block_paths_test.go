// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSiteBlockPathsJSONDecoding(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "send",
		"external": true,
		"addr": "192.168.0.123:1443",
		"block-paths": ["/", "/login", "/api/ws", "/api/upload"]
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	want := []string{"/", "/login", "/api/ws", "/api/upload"}
	if !reflect.DeepEqual(site.BlockPaths, want) {
		t.Errorf("block-paths = %v, want %v", site.BlockPaths, want)
	}
}

func TestCaddyfileBlockPathsBlocksEveryClient(t *testing.T) {
	got := renderCaddyfileForTest(t, []Site{{
		Subdomain:  "send",
		External:   true,
		Addr:       "192.168.0.123:1443",
		BlockPaths: []string{"/", "/api/upload"},
	}})

	wantParts := []string{
		"@send-blocked-paths {",
		"host send.5058cl.hhj.me",
		"path / /api/upload",
		"handle @send-blocked-paths {",
		"abort",
	}
	for _, part := range wantParts {
		if !strings.Contains(got, part) {
			t.Errorf("generated Caddyfile is missing %q\n%s", part, got)
		}
	}

	blockAt := strings.Index(got, "@send-blocked-paths {")
	proxyAt := strings.Index(got, "reverse_proxy 192.168.0.123:1443")
	if blockAt == -1 || proxyAt == -1 || blockAt > proxyAt {
		t.Fatalf("blocked-path handler must appear before the proxy handler\n%s", got)
	}
	blockEnd := strings.Index(got[blockAt:], "}")
	if blockEnd == -1 {
		t.Fatalf("could not find end of blocked-path matcher\n%s", got)
	}
	block := got[blockAt : blockAt+blockEnd]
	if strings.Contains(block, "not remote_ip") {
		t.Errorf("blocked paths must apply to every client, not just external clients\n%s", block)
	}
}

func TestCaddyfileBlockPathsAppliesToMtlsSites(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{
		Subdomain:  "send",
		External:   true,
		Addr:       "192.168.0.123:1443",
		Mtls:       true,
		BlockPaths: []string{"/api/upload"},
	}}

	got := renderMtlsTestCaddyfile(t, cfg)
	exactAt := strings.Index(got, "send.5058cl.hhj.me {")
	if exactAt == -1 {
		t.Fatalf("mTLS exact-host block not found\n%s", got)
	}
	exact := got[exactAt:]

	for _, part := range []string{
		"@send-blocked-paths {",
		"path /api/upload",
		"handle @send-blocked-paths {",
		"abort",
	} {
		if !strings.Contains(exact, part) {
			t.Errorf("mTLS site block is missing %q\n%s", part, exact)
		}
	}
	blockAt := strings.Index(exact, "@send-blocked-paths {")
	if blockAt == -1 {
		t.Fatalf("could not locate blocked-path matcher in mTLS block\n%s", exact)
	}
	blockEnd := strings.Index(exact[blockAt:], "}")
	if blockEnd == -1 {
		t.Fatalf("could not find end of blocked-path matcher in mTLS block\n%s", exact)
	}
	if block := exact[blockAt : blockAt+blockEnd]; strings.Contains(block, "not remote_ip") {
		t.Errorf("blocked paths must apply to every client, not just external clients\n%s", block)
	}
}
