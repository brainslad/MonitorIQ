// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brainslad/monitoriq/internal/config"
	"github.com/brainslad/monitoriq/internal/store"
)

func TestAccountCheckLimit(t *testing.T) {
	s := &Server{Cfg: &config.Config{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), limiter: newLoginLimiter()}
	r := httptest.NewRequest(http.MethodPost, "/account/2fa/disable", nil)
	u, other := &store.User{ID: 1}, &store.User{ID: 2}
	calls := 0
	try := func(u *store.User, ok bool) string {
		return s.accountCheck(r, u, "2fa", "wrong", func() bool { calls++; return ok })
	}
	for i := 0; i < loginMaxFails-1; i++ {
		if msg := try(u, false); msg != "wrong" {
			t.Fatalf("attempt %d: %q", i+1, msg)
		}
	}
	// A correct answer clears the count.
	if msg := try(u, true); msg != "" {
		t.Fatal(msg)
	}
	for i := 0; i < loginMaxFails; i++ {
		if msg := try(u, false); msg != "wrong" {
			t.Fatalf("attempt %d after a reset: %q", i+1, msg)
		}
	}
	// Once blocked, even a correct answer is not looked at.
	calls = 0
	if msg := try(u, true); msg == "" || msg == "wrong" || calls != 0 {
		t.Fatalf("not blocked: %q, %d checks", msg, calls)
	}
	if msg := try(other, true); msg != "" {
		t.Fatalf("another user is blocked too: %q", msg)
	}
}
