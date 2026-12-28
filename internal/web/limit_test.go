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
	"time"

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

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter()
	try := func(key string) bool {
		done, ok := l.begin(key)
		if ok {
			done()
		}
		return ok
	}
	// Signing in as "mallory" clears only the failures of "mallory".
	for i := 0; i < loginMaxFails-1; i++ {
		l.fail("ip", "admin")
	}
	l.fail("ip", "Mallory")
	if try("ip") {
		t.Fatal("not blocked after the limit")
	}
	l.forgive("ip", "mallory")
	if !try("ip") {
		t.Fatal("own failures not cleared")
	}
	l.fail("ip", "admin")
	l.forgive("ip", "mallory")
	if try("ip") {
		t.Fatal("another account cleared the failures of admin")
	}
	// Checks in progress count.
	var dones []func()
	for i := 0; i < loginMaxFails; i++ {
		done, ok := l.begin("ip2", "user:1")
		if !ok {
			t.Fatalf("check %d refused", i+1)
		}
		dones = append(dones, done)
	}
	if try("ip2") || try("user:1") {
		t.Fatal("too many checks at the same time")
	}
	for _, d := range dones {
		d()
	}
	if !try("ip2") || !try("user:1") || len(l.running) != 0 {
		t.Fatal("finished checks still count")
	}
	// Old failures of addresses that never come back are forgotten.
	l.failures["old"] = []failure{{at: time.Now().Add(-loginWindow - time.Second)}}
	l.swept = time.Time{}
	l.fail("ip3", "x")
	if _, ok := l.failures["old"]; ok {
		t.Fatal("old address kept")
	}
}
