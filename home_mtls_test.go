// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigHomeMtlsJSONDecoding(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"home-mtls": true}`), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if !cfg.HomeMtls {
		t.Error("home-mtls = false, want true")
	}
}

func TestValidateRequiresMtlsCAForHomeMtls(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.MtlsCA = ""
	cfg.HomeMtls = true
	cfg.Sites = []Site{{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"}}

	err := cfg.Validate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "mtls-ca") {
		t.Fatalf("Validate() error = %v, want an error mentioning mtls-ca", err)
	}

	cfg.MtlsCA = testMtlsCA
	if err := cfg.Validate(context.Background()); err != nil {
		t.Fatalf("Validate() with mtls-ca set returned error: %v", err)
	}
}

func TestCaddyfileHomeMtlsUsesApexOnlyExactHostBlock(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.HomeMtls = true
	cfg.Sites = []Site{
		{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"},
		{Subdomain: "secure", External: true, Addr: "10.0.0.6:8443", Mtls: true},
	}

	got := renderMtlsTestCaddyfile(t, cfg)

	if strings.Contains(got, "*.5058cl.hhj.me, 5058cl.hhj.me {") {
		t.Errorf("home mTLS must remove the apex from the wildcard block\n%s", got)
	}
	wildcardAt := strings.Index(got, "*.5058cl.hhj.me {")
	homeAt := strings.Index(got, "\n5058cl.hhj.me {")
	secureAt := strings.Index(got, "\nsecure.5058cl.hhj.me {")
	if wildcardAt == -1 || homeAt == -1 || secureAt == -1 || !(wildcardAt < homeAt && homeAt < secureAt) {
		t.Fatalf("could not locate wildcard, home, and mTLS site blocks\n%s", got)
	}

	wildcard := got[wildcardAt:homeAt]
	if strings.Contains(wildcard, "client_auth") {
		t.Errorf("home mTLS must not add client authentication to the wildcard block\n%s", wildcard)
	}
	if !strings.Contains(wildcard, "@public host public.5058cl.hhj.me") {
		t.Errorf("non-mTLS subdomain must remain in the wildcard block\n%s", wildcard)
	}

	homeBlock := got[homeAt:secureAt]
	wantHomeParts := []string{
		"tls /etc/caddy/cert.pem /etc/caddy/key.pem {",
		"client_auth {",
		"mode require_and_verify",
		"trust_pool file " + testMtlsCA,
		"root * /srv/www",
		"file_server",
	}
	for _, part := range wantHomeParts {
		if !strings.Contains(homeBlock, part) {
			t.Errorf("home mTLS block is missing %q\n%s", part, homeBlock)
		}
	}
	if strings.Contains(homeBlock, "home-external") || strings.Contains(homeBlock, "not remote_ip") {
		t.Errorf("home mTLS must require a certificate rather than use an IP-based restriction\n%s", homeBlock)
	}
	if count := strings.Count(got, "client_auth"); count != 2 {
		t.Errorf("client_auth block count = %d, want home plus one mTLS site\n%s", count, got)
	}
}
