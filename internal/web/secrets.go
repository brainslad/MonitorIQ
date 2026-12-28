// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/brainslad/monitoriq/internal/auth"
	"github.com/brainslad/monitoriq/internal/notify"
)

// A saved secret (SMTP or LDAP password, OIDC client secret) is only sent to
// the server it was typed for. Otherwise an administrator, who cannot read
// it, could point MonitorIQ at a server of their own and receive it.

func smtpDest(st notify.Settings) string {
	return secretDest(st.InsecureSkipVerify, st.Host)
}

func ldapDest(c auth.LDAPConfig) string {
	return secretDest(c.InsecureSkipVerify, c.URL, fmt.Sprint(c.StartTLS))
}

func oidcDest(c auth.OIDCConfig) string { return secretDest(false, c.Issuer) }

func secretDest(insecure bool, parts ...string) string {
	return fmt.Sprintf("%q %t", strings.ToLower(strings.Join(parts, " ")), insecure)
}

// sealSecret seals a secret that is carried along in a form shown again.
func (s *Server) sealSecret(secret, kind, dest string) string {
	enc, _ := s.Box.Seal(secret, "form:"+kind+":"+dest)
	return enc
}

// secretField describes a secret whose field may be left empty in a form to
// keep the current value.
type secretField struct {
	field, clear, kind string // form fields ("<field>_enc" carries the sealed value) and kind
	label              string
	dest               string // server in the form
	saved, savedDest   string // stored secret and the server it belongs to
}

// formSecret returns the secret to use, or an error when it has to be typed
// again because the server changed.
func (s *Server) formSecret(r *http.Request, f secretField) (string, error) {
	if v := r.PostFormValue(f.field); v != "" || formBool(r, f.clear) {
		return v, nil
	}
	if v, err := s.Box.Open(r.PostFormValue(f.field+"_enc"), "form:"+f.kind+":"+f.dest); err == nil && v != "" {
		return v, nil
	}
	if f.saved == "" || f.dest == f.savedDest {
		return f.saved, nil
	}
	return "", fmt.Errorf("the server or its certificate check changed: type the %s again", f.label)
}
