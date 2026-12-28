// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/brainslad/monitoriq/internal/auth"
	"github.com/brainslad/monitoriq/internal/notify"
)

func postForm(v url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestSavedSecretStaysWithItsServer(t *testing.T) {
	box, err := auth.NewBox([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Box: box}
	old := notify.Settings{Host: "smtp.example.com", Port: 587, Security: "starttls", Username: "u", Password: "saved"}
	oldEnc := s.sealSecret("saved", "smtp-password", smtpDest(old))
	for _, c := range []struct {
		name string
		form url.Values
		want string
		fail bool
	}{
		{"same server", url.Values{"host": {"SMTP.example.com"}, "username": {"u"}}, "saved", false},
		{"same server, port written", url.Values{"host": {"smtp.example.com"}, "port": {"587"}, "username": {"u"}}, "saved", false},
		{"other port", url.Values{"host": {"smtp.example.com"}, "port": {"2525"}, "username": {"u"}}, "", true},
		{"no encryption", url.Values{"host": {"smtp.example.com"}, "port": {"587"}, "security": {"none"}, "username": {"u"}}, "", true},
		{"other server", url.Values{"host": {"evil.example"}, "username": {"u"}}, "", true},
		{"other server, sealed value of the first", url.Values{"host": {"evil.example"}, "username": {"u"}, "password_enc": {oldEnc}}, "", true},
		{"certificate checks off", url.Values{"host": {"smtp.example.com"}, "username": {"u"}, "insecure": {"1"}}, "", true},
		{"other server, typed again", url.Values{"host": {"mail.example"}, "username": {"u"}, "password": {"new"}}, "new", false},
		{"other server, removed", url.Values{"host": {"mail.example"}, "username": {"u"}, "clear_password": {"1"}}, "", false},
		{"other server, no username", url.Values{"host": {"localhost"}}, "", false},
	} {
		if c.form.Get("security") == "" {
			c.form.Set("security", "starttls")
		}
		st, err := s.emailFromForm(postForm(c.form), old)
		if st.Password != c.want || (err != nil) != c.fail {
			t.Errorf("%s: password %q, err %v", c.name, st.Password, err)
		}
	}

	oldAuth := auth.Settings{LDAP: auth.LDAPConfig{URL: "ldaps://dc1", BindPassword: "bind"},
		OIDC: auth.OIDCConfig{Issuer: "https://idp", ClientSecret: "client"}}
	same := url.Values{"ldap_url": {"ldaps://dc1"}, "oidc_issuer": {"https://idp/"}}
	st, err := s.authFromForm(postForm(same), oldAuth)
	if err != nil || st.LDAP.BindPassword != "bind" || st.OIDC.ClientSecret != "client" {
		t.Errorf("same servers: %+v %v", st, err)
	}
	path := url.Values{"ldap_url": {"ldaps://dc1"}, "oidc_issuer": {"https://IDP/"}, "ldap_start_tls": {"1"}}
	if st, err := s.authFromForm(postForm(path), oldAuth); err == nil || st.LDAP.BindPassword != "" {
		t.Errorf("connection changed: %+v %v", st, err)
	}
	other := url.Values{"ldap_url": {"ldaps://evil"}, "oidc_issuer": {"https://evil"}}
	st, err = s.authFromForm(postForm(other), oldAuth)
	if err == nil || st.LDAP.BindPassword != "" || st.OIDC.ClientSecret != "" {
		t.Errorf("other servers: %+v %v", st, err)
	}
}
