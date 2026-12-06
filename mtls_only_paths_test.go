// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSiteMtlsOnlyPathsJSONDecoding(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "send",
		"external": true,
		"addr": "192.168.0.123:1443",
		"mtls-only-paths": ["/", "/login", "/api/ws", "/api/upload"]
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	want := []string{"/", "/login", "/api/ws", "/api/upload"}
	if !reflect.DeepEqual(site.MtlsOnlyPaths, want) {
		t.Errorf("mtls-only-paths = %v, want %v", site.MtlsOnlyPaths, want)
	}
}

func TestValidateRequiresMtlsCAForMtlsOnlyPaths(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.MtlsCA = ""
	cfg.Sites = []Site{{
		Subdomain:     "send",
		External:      true,
		Addr:          "192.168.0.123:1443",
		MtlsOnlyPaths: []string{"/api/upload"},
	}}

	err := cfg.Validate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "mtls-ca") {
		t.Fatalf("Validate() error = %v, want an error mentioning mtls-ca", err)
	}
}

func TestValidateRejectsMtlsAndMtlsOnlyPathsTogether(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{
		Subdomain:     "send",
		External:      true,
		Addr:          "192.168.0.123:1443",
		Mtls:          true,
		MtlsOnlyPaths: []string{"/api/upload"},
	}}

	err := cfg.Validate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "mtls-only-paths") {
		t.Fatalf("Validate() error = %v, want a conflict error mentioning mtls-only-paths", err)
	}
}

func TestCaddyfileMtlsOnlyPathsUsesOptionalClientAuthAndRouteGuard(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{
		Subdomain:     "send",
		External:      true,
		Addr:          "192.168.0.123:1443",
		InternalPaths: []string{"/admin"},
		MtlsOnlyPaths: []string{"/", "/login", "/api/ws", "/api/upload"},
	}}

	got := renderMtlsTestCaddyfile(t, cfg)

	wildcardAt := strings.Index(got, "*.5058cl.hhj.me, 5058cl.hhj.me {")
	exactAt := strings.Index(got, "send.5058cl.hhj.me {")
	if wildcardAt == -1 || exactAt == -1 || exactAt < wildcardAt {
		t.Fatalf("could not locate wildcard and per-route mTLS exact-host blocks\n%s", got)
	}
	wildcard := got[wildcardAt:exactAt]
	if strings.Contains(wildcard, "send.5058cl.hhj.me") {
		t.Errorf("per-route mTLS site must be omitted from the wildcard block\n%s", wildcard)
	}

	exact := got[exactAt:]
	wantParts := []string{
		"tls /etc/caddy/cert.pem /etc/caddy/key.pem {",
		"client_auth {",
		"mode verify_if_given",
		"trust_pool file " + testMtlsCA,
		"@send-mtls-only-paths {",
		"path / /login /api/ws /api/upload",
		"expression {http.request.tls.client.certificate_der_base64} == \"\"",
		"handle @send-mtls-only-paths {",
		"abort",
		"reverse_proxy 192.168.0.123:1443",
	}
	for _, part := range wantParts {
		if !strings.Contains(exact, part) {
			t.Errorf("per-route mTLS exact-host block is missing %q\n%s", part, exact)
		}
	}
	if strings.Contains(exact, "require_and_verify") {
		t.Errorf("per-route mTLS must use verify_if_given, not require_and_verify\n%s", exact)
	}

	internalAt := strings.Index(exact, "@send-internal-paths-external")
	mtlsOnlyAt := strings.Index(exact, "@send-mtls-only-paths")
	proxyAt := strings.Index(exact, "handle @send {")
	if internalAt == -1 || mtlsOnlyAt == -1 || proxyAt == -1 || !(internalAt < mtlsOnlyAt && mtlsOnlyAt < proxyAt) {
		t.Errorf("internal-paths guard must precede the mTLS-only guard, which must precede the proxy\n%s", exact)
	}
}
