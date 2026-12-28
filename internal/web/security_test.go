// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brainslad/monitoriq/internal/store"
)

func TestSafeNext(t *testing.T) {
	keep := []string{"/", "/export", "/monitors/3?range=7d", "/admin/monitors?group=2&by=host"}
	for _, v := range keep {
		if got := safeNext(v); got != v {
			t.Errorf("safeNext(%q) = %q, want it kept", v, got)
		}
	}
	refuse := []string{"", "x", "https://evil.example", "//evil.example", "/\\evil.example",
		"/\t/evil.example", "/\n/evil.example", "/\r/evil.example", "/ /evil.example", "/a\\b", "/\x00", "/\x7f"}
	for _, v := range refuse {
		if got := safeNext(v); got != "/" {
			t.Errorf("safeNext(%q) = %q, want /", v, got)
		}
	}
}

func TestCrossSite(t *testing.T) {
	cases := []struct {
		fetchSite, origin string
		want              bool
	}{
		{"", "", false},
		{"same-origin", "", false},
		{"same-site", "", true},
		{"none", "", false},
		{"cross-site", "", true},
		{"", "https://uptime.example", false},
		{"", "https://evil.example", true},
		{"", "null", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "https://uptime.example/login", nil)
		if c.fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", c.fetchSite)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := crossSite(r); got != c.want {
			t.Errorf("crossSite(fetch=%q origin=%q) = %v, want %v", c.fetchSite, c.origin, got, c.want)
		}
	}
}

func TestStaticNoListing(t *testing.T) {
	s := &Server{}
	h := s.Handler()
	for path, want := range map[string]int{"/static/": 404, "/static/fonts/": 404, "/static/app.css": 200} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestStaticVersioned(t *testing.T) {
	h := (&Server{}).Handler()
	u := assetURL("app.css")
	if !strings.HasPrefix(u, "/static/app.css?v=") || len(assetVersion()) != 12 {
		t.Fatalf("assetURL = %q", u)
	}
	for path, want := range map[string]string{
		u:                     "public, max-age=31536000, immutable",
		"/static/app.css":     "no-cache",
		"/static/app.css?v=x": "no-cache",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != want {
			t.Errorf("GET %s = %d %q, want %q", path, rec.Code, rec.Header().Get("Cache-Control"), want)
		}
	}
}

func TestRequireAdmin(t *testing.T) {
	s := &Server{}
	ok := s.requireAdmin(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, c := range []struct {
		role, method, path string
		want               int
	}{
		{store.RoleAdmin, http.MethodPost, "/admin/hosts/new", http.StatusNoContent},
		{store.RoleAdmin, http.MethodGet, "/admin/users", http.StatusNoContent},
		{store.RoleViewer, http.MethodPost, "/admin/hosts/new", http.StatusForbidden},
		{store.RoleViewer, http.MethodPost, "/monitors/1/check", http.StatusForbidden},
		{store.RoleViewer, http.MethodGet, "/api/anything", http.StatusForbidden},
		{"", http.MethodPost, "/admin/users", http.StatusForbidden},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxUser, &store.User{Role: c.role}))
		rec := httptest.NewRecorder()
		ok(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s %s as %q = %d, want %d", c.method, c.path, c.role, rec.Code, c.want)
		}
	}
}

func TestCheckSVG(t *testing.T) {
	ok := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#123"/></svg>`,
		`<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><linearGradient id="g"/></defs><use xlink:href="#g"/><image href="data:image/png;base64,AAAA"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><style>.a{fill:red}</style><text class="a">Logo</text></svg>`,
	}
	for _, v := range ok {
		if _, err := logoType([]byte(v)); err != nil {
			t.Errorf("logoType(%q) = %v, want it accepted", v, err)
		}
	}
	bad := []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><rect ONCLICK="x()"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><a href="javascript:alert(1)"><text>x</text></a></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://evil.example/x.png"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="https://evil.example/s.svg#a"/></svg>`,
		`<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg xmlns="http://www.w3.org/2000/svg">&x;</svg>`,
		`<?xml-stylesheet href="https://evil.example/a.css"?><svg xmlns="http://www.w3.org/2000/svg"/>`,
	}
	for _, v := range bad {
		if _, err := logoType([]byte(v)); err == nil {
			t.Errorf("logoType(%q) accepted, want it refused", v)
		}
	}
}

func TestDrillTimeRange(t *testing.T) {
	s := &Server{}
	for _, v := range []string{"0001-01-01T00:00:00Z", "9999-12-31T23:00:00Z", "x", ""} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/dashboard/drill?hours=24&t="+v, nil)
		s.handleDashboardDrill(rec, r)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("t=%q: status %d, want 400", v, rec.Code)
		}
	}
}

func TestLimitForms(t *testing.T) {
	h := limitForms(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	for _, c := range []struct {
		path    string
		size    int
		chunked bool
		want    int
	}{
		{"/login", 1000, false, 200},
		{"/login", maxLoginBody + 1, false, http.StatusRequestEntityTooLarge},
		{"/login", maxLoginBody + 1, true, http.StatusTeapot}, // size not announced: cut while reading
		{"/admin/monitors/move", maxLoginBody + 1, false, 200},
		{"/admin/monitors/move", maxFormBody + 1, false, http.StatusRequestEntityTooLarge},
		{"/admin/branding", maxFormBody + 1, false, 200}, // has its own limit
	} {
		r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader("a="+strings.Repeat("x", c.size-2)))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c.chunked {
			r.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s, %d bytes: %d, want %d", c.path, c.size, rec.Code, c.want)
		}
	}
}

func TestOIDCErrorText(t *testing.T) {
	if got := oidcErrorText("server_error"); !strings.Contains(got, "server_error") {
		t.Errorf("known code not shown: %q", got)
	}
	if got := oidcErrorText("call 555-0100 to unlock"); strings.Contains(got, "555") {
		t.Errorf("text of the link shown: %q", got)
	}
}
