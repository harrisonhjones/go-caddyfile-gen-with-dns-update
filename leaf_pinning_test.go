// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const testLeafFolder = "/data/caddy/mtls-clients"

func TestConfigMtlsLeafFolderJSONDecoding(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"mtls-leaf-folder": "/data/caddy/mtls-clients"}`), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if cfg.MtlsLeafFolder != testLeafFolder {
		t.Errorf("mtls-leaf-folder = %q, want %q", cfg.MtlsLeafFolder, testLeafFolder)
	}
}

func leafPinningTestConfig() Config {
	cfg := baseMtlsTestConfig()
	cfg.HomeMtls = true
	cfg.Sites = []Site{
		{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"},
		{Subdomain: "secure", External: true, Addr: "10.0.0.6:8443", Mtls: true},
		{Subdomain: "private", Addr: "10.0.0.7:8443", Mtls: true},
	}
	return cfg
}

func TestCaddyfileLeafFolderAddedToEveryClientAuthBlock(t *testing.T) {
	cfg := leafPinningTestConfig()
	cfg.MtlsLeafFolder = testLeafFolder

	got := renderMtlsTestCaddyfile(t, cfg)

	clientAuth := strings.Count(got, "client_auth {")
	if clientAuth != 3 {
		t.Fatalf("client_auth block count = %d, want 3 (home + two mTLS sites)\n%s", clientAuth, got)
	}
	verifiers := strings.Count(normalizeMtlsTestWhitespace(got),
		"verifier leaf { folder "+testLeafFolder+" }")
	if verifiers != clientAuth {
		t.Errorf("leaf verifier count = %d, want one per client_auth block (%d)\n%s", verifiers, clientAuth, got)
	}

	// The verifier belongs inside client_auth, after the CA trust pool.
	poolAt := strings.Index(got, "trust_pool file "+testMtlsCA)
	leafAt := strings.Index(got, "verifier leaf {")
	if poolAt == -1 || leafAt == -1 || leafAt < poolAt {
		t.Errorf("leaf verifier must follow the trust pool\n%s", got)
	}
}

func TestCaddyfileLeafFolderOmittedWhenUnset(t *testing.T) {
	got := renderMtlsTestCaddyfile(t, leafPinningTestConfig())
	if strings.Contains(got, "verifier leaf") {
		t.Errorf("leaf verifier emitted without mtls-leaf-folder\n%s", got)
	}
}

func TestCaddyfileLeafFolderNotAddedToWildcardBlock(t *testing.T) {
	cfg := leafPinningTestConfig()
	cfg.MtlsLeafFolder = testLeafFolder

	got := renderMtlsTestCaddyfile(t, cfg)
	homeAt := strings.Index(got, "\n5058cl.hhj.me {")
	if homeAt == -1 {
		t.Fatalf("could not find the home mTLS block\n%s", got)
	}
	if strings.Contains(got[:homeAt], "verifier leaf") {
		t.Errorf("wildcard block (no client auth) must not get a leaf verifier\n%s", got[:homeAt])
	}
}
