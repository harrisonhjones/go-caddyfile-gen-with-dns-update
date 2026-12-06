// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"text/template"
)

func TestIndexDataSortsSitesCaseInsensitively(t *testing.T) {
	sites := []Site{
		{Subdomain: "banana", External: true},
		{Subdomain: "Apple", External: false},
		{Subdomain: "cherry", External: true},
		{Subdomain: "apricot", External: false},
	}
	original := append([]Site(nil), sites...)
	data := caddyfileData{Sites: sites}

	indexData := data.withSortedSitesForIndex()

	want := []string{"Apple", "apricot", "banana", "cherry"}
	if got := siteSubdomains(indexData.Sites); !reflect.DeepEqual(got, want) {
		t.Fatalf("index site order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(data.Sites, original) {
		t.Fatalf("index sorting mutated source sites: got %v, want %v", siteSubdomains(data.Sites), siteSubdomains(original))
	}
}

func TestIndexHTMLSortsWithinExternalAndInternalGroups(t *testing.T) {
	sites := []Site{
		{Subdomain: "zulu", External: true},
		{Subdomain: "Charlie", External: false},
		{Subdomain: "apple", External: true},
		{Subdomain: "Beta", External: false},
		{Subdomain: "Mike", External: true},
		{Subdomain: "alpha", External: false},
	}
	data := caddyfileData{Domain: "example.test", Sites: sites}

	html := renderTemplate(t, indexHTMLTmpl, data.withSortedSitesForIndex())
	groups := indexLinksByGroup(t, html)

	if want := []string{"apple", "Mike", "zulu"}; !reflect.DeepEqual(groups["External"], want) {
		t.Errorf("External links = %v, want %v", groups["External"], want)
	}
	if want := []string{"alpha", "Beta", "Charlie"}; !reflect.DeepEqual(groups["Internal"], want) {
		t.Errorf("Internal links = %v, want %v", groups["Internal"], want)
	}
}

func TestCaddyfileKeepsConfigOrderAfterIndexSort(t *testing.T) {
	sites := []Site{
		{Subdomain: "zulu", External: true, Addr: "zulu:80"},
		{Subdomain: "alpha", External: false, Addr: "alpha:80"},
		{Subdomain: "Mike", External: true, Addr: "mike:80"},
	}
	data := caddyfileData{
		Domain:       "example.test",
		InternalCIDR: "192.168.0.0/24",
		CertFile:     "/etc/caddy/cert.pem",
		KeyFile:      "/etc/caddy/key.pem",
		WebRoot:      "/srv/www",
		Sites:        sites,
	}
	original := append([]Site(nil), sites...)

	_ = data.withSortedSitesForIndex()
	caddyfile := renderTemplate(t, caddyfileTmpl, data)

	if !reflect.DeepEqual(data.Sites, original) {
		t.Fatalf("index sorting mutated Caddyfile sites: got %v, want %v", siteSubdomains(data.Sites), siteSubdomains(original))
	}
	zulu := strings.Index(caddyfile, "@zulu host")
	alpha := strings.Index(caddyfile, "@alpha host")
	mike := strings.Index(caddyfile, "@Mike host")
	if zulu == -1 || alpha == -1 || mike == -1 {
		t.Fatalf("Caddyfile missing expected host matchers:\n%s", caddyfile)
	}
	if !(zulu < alpha && alpha < mike) {
		t.Errorf("Caddyfile host order changed: zulu=%d alpha=%d Mike=%d, want config order", zulu, alpha, mike)
	}
}

func siteSubdomains(sites []Site) []string {
	subdomains := make([]string, len(sites))
	for i, site := range sites {
		subdomains[i] = site.Subdomain
	}
	return subdomains
}

func renderTemplate(t *testing.T, source string, data any) string {
	t.Helper()
	tmpl, err := template.New("test").Funcs(template.FuncMap{
		"not":   func(b bool) bool { return !b },
		"proxy": func(s Site) bool { return s.Proxy == nil || *s.Proxy },
	}).Parse(source)
	if err != nil {
		t.Fatalf("parse template: %v", err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	return out.String()
}

func indexLinksByGroup(t *testing.T, html string) map[string][]string {
	t.Helper()
	linkPattern := regexp.MustCompile(`<a\b[^>]*>(.*?)</a>`)
	groups := make(map[string][]string)
	for _, group := range []string{"External", "Internal"} {
		marker := "<h2>" + group + "</h2>"
		start := strings.Index(html, marker)
		if start == -1 {
			t.Fatalf("missing %s section", group)
		}
		section := html[start+len(marker):]
		end := strings.Index(section, "</ul>")
		if end == -1 {
			t.Fatalf("missing %s link list", group)
		}
		matches := linkPattern.FindAllStringSubmatch(section[:end], -1)
		for _, match := range matches {
			groups[group] = append(groups[group], match[1])
		}
	}
	return groups
}
