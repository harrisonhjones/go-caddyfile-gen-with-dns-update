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

type descriptionIndexData struct {
	Domain string
	Sites  []Site
}

type descriptionCaddyfileData struct {
	Domain       string
	InternalCIDR string
	CertFile     string
	KeyFile      string
	WebRoot      string
	Sites        []Site
}

func renderIndexForDescriptionTest(t *testing.T, sites []Site) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "index.html")
	data := descriptionIndexData{
		Domain: "5058cl.hhj.me",
		Sites:  sites,
	}
	funcs := template.FuncMap{
		"not":   func(b bool) bool { return !b },
		"proxy": func(s Site) bool { return s.Proxy == nil || *s.Proxy },
	}

	if err := generateHTML(indexHTMLTmpl, dest, funcs, data); err != nil {
		t.Fatalf("generate index.html: %v", err)
	}
	contents, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read generated index.html: %v", err)
	}
	return string(contents)
}

func renderCaddyfileForDescriptionTest(t *testing.T, sites []Site) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "Caddyfile")
	data := descriptionCaddyfileData{
		Domain:       "5058cl.hhj.me",
		InternalCIDR: "192.168.0.0/24",
		CertFile:     "/etc/caddy/cert.pem",
		KeyFile:      "/etc/caddy/key.pem",
		WebRoot:      "/var/www",
		Sites:        sites,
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

func TestSiteDescriptionJSONDecoding(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "docs",
		"external": true,
		"addr": "192.168.0.123:8080",
		"description": "Internal documentation"
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	if site.Description != "Internal documentation" {
		t.Errorf("description = %q, want %q", site.Description, "Internal documentation")
	}
}

func TestSiteDescriptionIsOptionalInJSON(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{"subdomain":"docs"}`), &site); err != nil {
		t.Fatalf("unmarshal site without description: %v", err)
	}

	if site.Description != "" {
		t.Errorf("description = %q, want empty", site.Description)
	}
}

func TestIndexRendersDescriptionBeneathSiteLink(t *testing.T) {
	site := Site{
		Subdomain:   "docs",
		Description: "Internal documentation",
	}

	got := renderIndexForDescriptionTest(t, []Site{site})
	link := `<a href="https://docs.5058cl.hhj.me">docs</a>`
	description := `<div class="description">Internal documentation</div>`

	if !strings.Contains(got, link) {
		t.Errorf("generated index is missing the site link %q\ngot:\n%s", link, got)
	}
	if !strings.Contains(got, description) {
		t.Errorf("generated index is missing the description %q\ngot:\n%s", description, got)
	}
	if linkAt, descriptionAt := strings.Index(got, link), strings.Index(got, description); linkAt == -1 || descriptionAt == -1 || descriptionAt < linkAt {
		t.Errorf("description must appear beneath the site link\ngot:\n%s", got)
	}
}

func TestIndexOmitsEmptyDescription(t *testing.T) {
	site := Site{Subdomain: "docs"}

	got := renderIndexForDescriptionTest(t, []Site{site})

	if strings.Contains(got, `<div class="description">`) {
		t.Errorf("site without a description should not render a description element\ngot:\n%s", got)
	}
}

func TestIndexEscapesDescription(t *testing.T) {
	site := Site{
		Subdomain:   "docs",
		Description: `<b>Fish & Chips</b>`,
	}

	got := renderIndexForDescriptionTest(t, []Site{site})

	if strings.Contains(got, `<b>Fish & Chips</b>`) {
		t.Errorf("description was rendered as raw HTML\ngot:\n%s", got)
	}
	want := `&lt;b&gt;Fish &amp; Chips&lt;/b&gt;`
	if !strings.Contains(got, want) {
		t.Errorf("description was not escaped; want %q\ngot:\n%s", want, got)
	}
}

func TestCaddyfileUnaffectedByDescription(t *testing.T) {
	withDescription := Site{
		Subdomain:   "docs",
		External:    true,
		Addr:        "192.168.0.123:8080",
		Description: "Internal documentation",
	}
	withoutDescription := Site{
		Subdomain: "docs",
		External:  true,
		Addr:      "192.168.0.123:8080",
	}

	got := renderCaddyfileForDescriptionTest(t, []Site{withDescription})
	want := renderCaddyfileForDescriptionTest(t, []Site{withoutDescription})

	if got != want {
		t.Errorf("description changed the generated Caddyfile\nwith description:\n%s\nwithout description:\n%s", got, want)
	}
	if strings.Contains(got, "Internal documentation") {
		t.Errorf("description leaked into the Caddyfile\ngot:\n%s", got)
	}
}
