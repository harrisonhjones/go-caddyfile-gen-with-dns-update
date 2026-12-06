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

func TestResolveSiteIconsURLPassthrough(t *testing.T) {
	const iconURL = "https://cdn.example.com/icons/docs.png"
	webRoot := t.TempDir()
	sites := []Site{{Subdomain: "docs", Icon: iconURL}}

	if err := resolveSiteIcons(sites, t.TempDir(), webRoot); err != nil {
		t.Fatalf("resolveSiteIcons: %v", err)
	}

	if sites[0].IconURL != iconURL {
		t.Fatalf("IconURL = %q, want %q", sites[0].IconURL, iconURL)
	}
	if _, err := os.Stat(filepath.Join(webRoot, iconsDirName)); !os.IsNotExist(err) {
		t.Errorf("URL icon should not create a local icons directory")
	}
}

func TestResolveSiteIconsCopiesLocalFile(t *testing.T) {
	configDir := t.TempDir()
	webRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(configDir, "assets"), 0o755); err != nil {
		t.Fatalf("create source directory: %v", err)
	}
	wantContents := []byte("local icon image")
	if err := os.WriteFile(filepath.Join(configDir, "assets", "docs-icon.png"), wantContents, 0o644); err != nil {
		t.Fatalf("write source icon: %v", err)
	}

	sites := []Site{{Subdomain: "docs", Icon: filepath.Join("assets", "docs-icon.png")}}
	if err := resolveSiteIcons(sites, configDir, webRoot); err != nil {
		t.Fatalf("resolveSiteIcons: %v", err)
	}

	if got, want := sites[0].IconURL, "icons/docs.png"; got != want {
		t.Errorf("IconURL = %q, want %q", got, want)
	}
	gotContents, err := os.ReadFile(filepath.Join(webRoot, "icons", "docs.png"))
	if err != nil {
		t.Fatalf("read copied icon: %v", err)
	}
	if string(gotContents) != string(wantContents) {
		t.Errorf("copied icon = %q, want %q", gotContents, wantContents)
	}
}

func TestResolveSiteIconsPreventsPathTraversal(t *testing.T) {
	configDir := t.TempDir()
	webRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "icon.png"), []byte("icon"), 0o644); err != nil {
		t.Fatalf("write source icon: %v", err)
	}

	sites := []Site{{Subdomain: "../../escaped", Icon: "icon.png"}}
	if err := resolveSiteIcons(sites, configDir, webRoot); err != nil {
		t.Fatalf("resolveSiteIcons: %v", err)
	}

	if got, want := sites[0].IconURL, "icons/escaped.png"; got != want {
		t.Errorf("IconURL = %q, want safe path %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(webRoot, "icons", "escaped.png")); err != nil {
		t.Errorf("safe icon was not written inside icons directory: %v", err)
	}
	for _, path := range []string{
		filepath.Join(webRoot, "escaped.png"),
		filepath.Join(filepath.Dir(webRoot), "escaped.png"),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("icon escaped icons directory at %s", path)
		}
	}
}

func TestResolveSiteIconsMissingFile(t *testing.T) {
	webRoot := t.TempDir()
	sites := []Site{{Subdomain: "docs", Icon: "missing.png"}}

	err := resolveSiteIcons(sites, t.TempDir(), webRoot)
	if err == nil {
		t.Fatal("resolveSiteIcons succeeded, want missing file error")
	}
	for _, want := range []string{"docs", "missing.png", "cannot access local image"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestResolveSiteIconsRejectsInvalidLocalFiles(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		configDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(configDir, "icon.png"), 0o755); err != nil {
			t.Fatalf("create directory: %v", err)
		}
		sites := []Site{{Subdomain: "docs", Icon: "icon.png"}}
		if err := resolveSiteIcons(sites, configDir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("error = %v, want non-regular file error", err)
		}
	})

	t.Run("unsupported extension", func(t *testing.T) {
		configDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(configDir, "icon.txt"), []byte("not an image"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		sites := []Site{{Subdomain: "docs", Icon: "icon.txt"}}
		if err := resolveSiteIcons(sites, configDir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsupported icon extension") {
			t.Fatalf("error = %v, want unsupported extension error", err)
		}
	})

	t.Run("empty image", func(t *testing.T) {
		configDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(configDir, "icon.png"), nil, 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		sites := []Site{{Subdomain: "docs", Icon: "icon.png"}}
		if err := resolveSiteIcons(sites, configDir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "empty") {
			t.Fatalf("error = %v, want empty file error", err)
		}
	})
}

func TestSiteIconURLCannotBeSetFromConfig(t *testing.T) {
	var site Site
	if err := json.Unmarshal([]byte(`{
		"subdomain": "docs",
		"icon": "https://cdn.example.com/docs.png",
		"IconURL": "https://attacker.example.com/tracker.png"
	}`), &site); err != nil {
		t.Fatalf("unmarshal site: %v", err)
	}

	if site.IconURL != "" {
		t.Errorf("IconURL was populated from config: %q", site.IconURL)
	}
	if site.Icon != "https://cdn.example.com/docs.png" {
		t.Errorf("Icon = %q, want configured icon", site.Icon)
	}
}

func TestCaddyfileIgnoresSiteIcons(t *testing.T) {
	plain := Site{
		Subdomain: "docs",
		External:  true,
		Addr:      "192.168.0.123:8080",
	}
	withIcon := plain
	withIcon.Icon = "https://cdn.example.com/docs.png"
	withIcon.IconURL = "https://cdn.example.com/docs.png"

	withoutIconOutput := renderCaddyfileForTest(t, []Site{plain})
	withIconOutput := renderCaddyfileForTest(t, []Site{withIcon})

	if withIconOutput != withoutIconOutput {
		t.Errorf("icon config changed generated Caddyfile\nwithout icon:\n%s\nwith icon:\n%s", withoutIconOutput, withIconOutput)
	}
	if strings.Contains(withIconOutput, "<img ") {
		t.Errorf("Caddyfile contains icon markup\n%s", withIconOutput)
	}
}

func TestIndexRendersIconOnlyWhenConfigured(t *testing.T) {
	sites := []Site{
		{
			Subdomain: "with-icon",
			External:  true,
			IconURL:   "https://cdn.example.com/icon.png?a=1&b=2",
		},
		{
			Subdomain: "without-icon",
			External:  true,
		},
	}

	got := renderIndexForTest(t, sites)

	if count := strings.Count(got, "<img "); count != 1 {
		t.Errorf("rendered %d icons, want exactly 1\n%s", count, got)
	}
	if !strings.Contains(got, `src="https://cdn.example.com/icon.png?a=1&amp;b=2"`) {
		t.Errorf("icon URL was not rendered with HTML attribute escaping\n%s", got)
	}
}

func TestIndexEscapesHTMLInIconAndSubdomain(t *testing.T) {
	sites := []Site{{
		Subdomain: `bad"><script>alert(1)</script>`,
		External:  true,
		IconURL:   "https://cdn.example.com/icon.png?a=1&b=2",
	}}

	got := renderIndexForTest(t, sites)

	if strings.Contains(got, "<script>alert(1)</script>") {
		t.Errorf("unescaped script tag in generated HTML\n%s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;") {
		t.Errorf("subdomain was not HTML escaped\n%s", got)
	}
	if !strings.Contains(got, "?a=1&amp;b=2") {
		t.Errorf("icon URL query was not attribute escaped\n%s", got)
	}
}

type testIndexData struct {
	Domain string
	Sites  []Site
}

func renderIndexForTest(t *testing.T, sites []Site) string {
	t.Helper()

	dest := filepath.Join(t.TempDir(), "index.html")
	data := testIndexData{
		Domain: "example.test",
		Sites:  sites,
	}
	funcs := template.FuncMap{
		"not":   func(b bool) bool { return !b },
		"proxy": func(s Site) bool { return s.Proxy == nil || *s.Proxy },
	}
	if err := generateHTML(indexHTMLTmpl, dest, funcs, data); err != nil {
		t.Fatalf("generate index: %v", err)
	}
	contents, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read generated index: %v", err)
	}
	return string(contents)
}
