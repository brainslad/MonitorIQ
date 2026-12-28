// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brainslad/monitoriq"
	"github.com/brainslad/monitoriq/internal/config"
	"github.com/brainslad/monitoriq/internal/store"
)

// The footer shows the version to signed-in users only, whatever the custom
// footer line says, and a page cannot bring its own value.
func TestFooterVersion(t *testing.T) {
	s, err := New(nil, &config.Config{}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.brand.loaded = true
	s.brand.b = Branding{Footer: "Contoso NOC"}

	footer := func(p *page) string {
		var buf bytes.Buffer
		if err := s.pages["login"].ExecuteTemplate(&buf, "footer", p); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	want := "MonitorIQ</a> " + monitoriq.Version() + " by "
	p := &page{User: &store.User{ID: 1}, Version: monitoriq.Version(), Brand: s.brand.b}
	if got := footer(p); !strings.Contains(got, want) || !strings.Contains(got, "Contoso NOC") {
		t.Errorf("signed in: %s", got)
	}

	p = &page{Version: "9.9.9"}
	w := httptest.NewRecorder()
	s.renderStatus(w, httptest.NewRequest(http.MethodGet, "/", nil), http.StatusNotFound, "notfound", p)
	if p.Version != monitoriq.Version() {
		t.Errorf("version from the page kept: %q", p.Version)
	}
	if strings.Contains(w.Body.String(), "(build ") {
		t.Error("version shown to a visitor who is not signed in")
	}
}
