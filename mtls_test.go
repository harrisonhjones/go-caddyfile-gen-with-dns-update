// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testMtlsCA = "/etc/caddy/client-ca.pem"

func renderMtlsTestCaddyfile(t *testing.T, cfg Config) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "Caddyfile")
	if err := generate(caddyfileTmpl, dest, templateFuncs(), newCaddyfileData(cfg)); err != nil {
		t.Fatalf("generate Caddyfile: %v", err)
	}
	contents, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read generated Caddyfile: %v", err)
	}
	return string(contents)
}

func baseMtlsTestConfig() Config {
	return Config{
		CaddyWebRoot: "/srv/www",
		LocalWebRoot: ".",
		Addr:         "192.168.0.123",
		MtlsCA:       testMtlsCA,
	}
}

func TestValidateRequiresMtlsCAForProxiedMtlsSite(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.MtlsCA = ""
	cfg.Sites = []Site{{Subdomain: "secure", External: true, Addr: "10.0.0.6:8443", Mtls: true}}

	err := cfg.Validate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "mtls-ca") {
		t.Fatalf("Validate() error = %v, want an error mentioning mtls-ca", err)
	}

	cfg.MtlsCA = testMtlsCA
	if err := cfg.Validate(context.Background()); err != nil {
		t.Fatalf("Validate() with mtls-ca set returned error: %v", err)
	}
}

func TestValidateDoesNotRequireMtlsCAForNonProxiedMtlsSite(t *testing.T) {
	proxy := false
	cfg := baseMtlsTestConfig()
	cfg.MtlsCA = ""
	cfg.Sites = []Site{{
		Subdomain: "secure",
		External:  true,
		Addr:      "10.0.0.6:8443",
		Mtls:      true,
		Proxy:     &proxy,
	}}

	if err := cfg.Validate(context.Background()); err != nil {
		t.Fatalf("Validate() should not require mtls-ca when the mTLS site is not proxied: %v", err)
	}
}

func TestCaddyfileMtlsSiteUsesExactHostBlockWithClientAuth(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{
		{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"},
		{Subdomain: "secure", External: true, Addr: "10.0.0.6:8443", Mtls: true},
	}

	got := renderMtlsTestCaddyfile(t, cfg)

	wantParts := []string{
		"secure.5058cl.hhj.me {",
		"tls /etc/caddy/cert.pem /etc/caddy/key.pem {",
		"client_auth {",
		"mode require_and_verify",
		"trust_pool file " + testMtlsCA,
	}
	for _, part := range wantParts {
		if !strings.Contains(got, part) {
			t.Errorf("generated Caddyfile missing %q\ngot:\n%s", part, got)
		}
	}

	if count := strings.Count(got, "client_auth"); count != 1 {
		t.Errorf("client_auth block count = %d, want exactly 1\ngot:\n%s", count, got)
	}

	exactAt := strings.Index(got, "secure.5058cl.hhj.me {")
	if exactAt == -1 {
		t.Fatalf("mTLS site has no exact-host block\ngot:\n%s", got)
	}
	exactBlock := got[exactAt:]
	if !strings.Contains(exactBlock, "reverse_proxy 10.0.0.6:8443") {
		t.Errorf("mTLS exact-host block is missing its reverse_proxy\ngot:\n%s", exactBlock)
	}
	if !strings.Contains(exactBlock, "# Fallback for otherwise unhandled requests") {
		t.Errorf("mTLS exact-host block is missing its fallback abort\ngot:\n%s", exactBlock)
	}
}

func TestCaddyfileNonMtlsSitesStayInWildcardBlock(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{
		{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"},
		{Subdomain: "secure", External: true, Addr: "10.0.0.6:8443", Mtls: true},
	}

	got := renderMtlsTestCaddyfile(t, cfg)

	wildcardAt := strings.Index(got, "*.5058cl.hhj.me, 5058cl.hhj.me {")
	exactAt := strings.Index(got, "secure.5058cl.hhj.me {")
	if wildcardAt == -1 || exactAt == -1 || exactAt < wildcardAt {
		t.Fatalf("could not locate wildcard and mTLS exact-host blocks\ngot:\n%s", got)
	}
	wildcard := got[wildcardAt:exactAt]

	if !strings.Contains(wildcard, "@public host public.5058cl.hhj.me") {
		t.Errorf("non-mTLS site is missing from the wildcard block\ngot:\n%s", wildcard)
	}
	if strings.Contains(wildcard, "secure.5058cl.hhj.me") {
		t.Errorf("mTLS site must be skipped in the wildcard block\ngot:\n%s", wildcard)
	}
	if strings.Contains(wildcard, "client_auth") {
		t.Errorf("wildcard block must not configure client_auth\ngot:\n%s", wildcard)
	}
}

func TestCaddyfileMtlsBlockEnforcesInternalPaths(t *testing.T) {
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{{
		Subdomain:     "secure",
		External:      true,
		Addr:          "10.0.0.6:8443",
		Mtls:          true,
		InternalPaths: []string{"/admin", "/api/private/*"},
	}}

	got := renderMtlsTestCaddyfile(t, cfg)

	exactAt := strings.Index(got, "secure.5058cl.hhj.me {")
	if exactAt == -1 {
		t.Fatalf("mTLS site has no exact-host block\ngot:\n%s", got)
	}
	exactBlock := got[exactAt:]

	wantRestriction := strings.Join([]string{
		"@secure-internal-paths-external {",
		"host secure.5058cl.hhj.me",
		"path /admin /api/private/*",
		"not remote_ip 192.168.0.0/24",
		"}",
		"handle @secure-internal-paths-external {",
		"abort",
		"}",
	}, " ")
	if !strings.Contains(normalizeMtlsTestWhitespace(exactBlock), wantRestriction) {
		t.Errorf("mTLS exact-host block is missing the internal-paths restriction\nwant: %s\ngot:\n%s", wantRestriction, exactBlock)
	}

	restrictionAt := strings.Index(exactBlock, "@secure-internal-paths-external")
	proxyAt := strings.Index(exactBlock, "handle @secure {")
	if restrictionAt == -1 || proxyAt == -1 || restrictionAt > proxyAt {
		t.Errorf("internal-paths restriction must appear before the mTLS site's proxy handler\ngot:\n%s", exactBlock)
	}
}

func TestCaddyfileWithoutMtlsMatchesLegacyOutput(t *testing.T) {
	proxy := false
	cfg := baseMtlsTestConfig()
	cfg.Sites = []Site{
		{Subdomain: "public", External: true, Addr: "10.0.0.2:8080"},
		{Subdomain: "private", External: false, Addr: "10.0.0.3:9000", InternalPaths: []string{"/admin"}},
		{Subdomain: "dns", External: true, Addr: "10.0.0.4:80", Proxy: &proxy},
	}

	data := newCaddyfileData(cfg)
	got := renderMtlsTestCaddyfile(t, cfg)

	legacyDest := filepath.Join(t.TempDir(), "Caddyfile.legacy")
	if err := generate(legacyCaddyfileTmpl, legacyDest, templateFuncs(), data); err != nil {
		t.Fatalf("generate legacy Caddyfile: %v", err)
	}
	legacy, err := os.ReadFile(legacyDest)
	if err != nil {
		t.Fatalf("read legacy Caddyfile: %v", err)
	}

	gotNormalized := strings.ReplaceAll(got, "\r\n", "\n")
	legacyNormalized := strings.ReplaceAll(string(legacy), "\r\n", "\n")
	if gotNormalized != legacyNormalized {
		t.Errorf("no-mTLS output changed from the legacy template\n--- got ---\n%s\n--- want ---\n%s", got, legacy)
	}
}

func normalizeMtlsTestWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// legacyCaddyfileTmpl is the template from before mTLS support. It is kept here
// so the no-mTLS output can be verified as byte-for-byte unchanged.
const legacyCaddyfileTmpl = `# Generated by caddy-gen — do not edit directly. Run ` + "`caddy-gen`" + ` to regenerate.
#
# Routes:
#   External:
{{- range .Sites }}{{ if and .External (proxy .) }}
#     {{ .Subdomain }}.{{ $.Domain }} -> {{ .Addr }}
{{- end }}{{ end }}
#   Internal:
{{- range .Sites }}{{ if and (not .External) (proxy .) }}
#     {{ .Subdomain }}.{{ $.Domain }} -> {{ .Addr }}
{{- end }}{{ end }}
#     {{ .Domain }} -> {{ .WebRoot }}

*.{{ .Domain }}, {{ .Domain }} {
    tls {{ .CertFile }} {{ .KeyFile }}

    # Internal clients only ({{ .InternalCIDR }})
    @internal remote_ip {{ .InternalCIDR }}
{{ range .Sites }}
    {{- if not (proxy .) }}{{ continue }}{{ end }}
    {{- $host := printf "%s.%s" .Subdomain $.Domain }}
    {{- if not .External }}
    @{{ .Subdomain }}-external {
        host {{ $host }}
        not remote_ip {{ $.InternalCIDR }}
    }
    handle @{{ .Subdomain }}-external {
        abort
    }
    {{ end }}
    {{- if .InternalPaths }}
    @{{ .Subdomain }}-internal-paths-external {
        host {{ $host }}
        path{{ range .InternalPaths }} {{ . }}{{ end }}
        not remote_ip {{ $.InternalCIDR }}
    }
    handle @{{ .Subdomain }}-internal-paths-external {
        abort
    }
    {{ end }}
    @{{ .Subdomain }} host {{ $host }}
    handle @{{ .Subdomain }} {
        reverse_proxy {{ .Addr }}
    }
{{ end }}
    @home-external {
        host {{ .Domain }}
        not remote_ip {{ .InternalCIDR }}
    }
    handle @home-external {
        abort
    }

    @home host {{ .Domain }}
    handle @home {
        root * {{ .WebRoot }}
        file_server
    }

    # Fallback for otherwise unhandled domains
    handle {
        abort
    }
}
`
