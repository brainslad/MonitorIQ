// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

package monitoriq

import (
	"regexp"
	"runtime/debug"
	"testing"
)

func TestVersion(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Number()) {
		t.Errorf("VERSION is %q, want x.y.z", Number())
	}
	if want := Number() + " (build " + Build() + ")"; Version() != want {
		t.Errorf("Version() = %q, want %q", Version(), want)
	}
}

func TestBuildID(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "91b15fdf79b68ac525bb6777e30c6e0724d660d9"}
	for _, c := range []struct {
		in   []debug.BuildSetting
		want string
	}{
		{nil, "unknown"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "false"}}, "91b15fd"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "true"}}, "91b15fd-modified"},
	} {
		if got := buildID(c.in); got != c.want {
			t.Errorf("buildID(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
