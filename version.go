// Copyright (C) 2026 Brainslad <https://github.com/brainslad>
// SPDX-License-Identifier: GPL-3.0-or-later
// Part of MonitorIQ. Licensed under the GNU GPL v3 or later with an author
// attribution term (section 7(b)); see LICENSE and NOTICE.

// Package monitoriq identifies the running program. Both values are fixed
// when it is compiled: no setting, environment variable or database value
// changes them.
package monitoriq

import (
	_ "embed"
	"runtime/debug"
	"strings"
	"sync"
)

//go:embed VERSION
var versionFile string

// Number is the version number, from the VERSION file ("1.2.3").
func Number() string { return strings.TrimSpace(versionFile) }

var build = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return buildID(info.Settings)
})

// Build is the commit the program was built from, as recorded by the Go
// compiler. "-modified" follows when the source had uncommitted changes. It
// is "unknown" when the program was not built from a git clone.
func Build() string { return build() }

func buildID(settings []debug.BuildSetting) string {
	var rev, suffix string
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				suffix = "-modified"
			}
		}
	}
	if rev == "" {
		return "unknown"
	}
	return rev[:min(len(rev), 7)] + suffix
}

// Version is what the footer, the command line and the reports show:
// "1.2.3 (build abc1234)".
func Version() string { return Number() + " (build " + Build() + ")" }
