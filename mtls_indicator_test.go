// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestIndexShowsMtlsStatusForEveryVisibleSite(t *testing.T) {
	proxy := false
	sites := []Site{
		{Subdomain: "secure", External: true, Mtls: true},
		{Subdomain: "open", External: true},
		{Subdomain: "internal-secure", External: false, Mtls: true},
		{Subdomain: "internal-open", External: false},
		{Subdomain: "dns-only", External: true, Proxy: &proxy, Mtls: true},
	}

	got := renderIndexForTest(t, sites)

	if count := strings.Count(got, `class="mtls-indicator mtls-locked"`); count != 2 {
		t.Errorf("locked mTLS indicator count = %d, want 2\n%s", count, got)
	}
	if count := strings.Count(got, `class="mtls-indicator mtls-unlocked"`); count != 2 {
		t.Errorf("unlocked mTLS indicator count = %d, want 2\n%s", count, got)
	}
	if count := strings.Count(got, `class="mtls-indicator`); count != 4 {
		t.Errorf("total mTLS indicator count = %d, want 4 (DNS-only sites are not rendered)\n%s", count, got)
	}
	if count := strings.Count(got, `title="mTLS enabled"`); count != 2 {
		t.Errorf("mTLS enabled label count = %d, want 2\n%s", count, got)
	}
	if count := strings.Count(got, `title="mTLS disabled"`); count != 2 {
		t.Errorf("mTLS disabled label count = %d, want 2\n%s", count, got)
	}
	if count := strings.Count(got, `<svg`); count != 4 {
		t.Errorf("inline lock icon count = %d, want 4\n%s", count, got)
	}

	secureLink := regexp.MustCompile(`<a href="https://secure\.example\.test">secure</a>\s*<span class="mtls-indicator mtls-locked"`)
	if !secureLink.MatchString(got) {
		t.Errorf("locked indicator must appear immediately after the site link\n%s", got)
	}
	if strings.Contains(got, "dns-only") {
		t.Errorf("DNS-only site should not be rendered on the index page\n%s", got)
	}
}
