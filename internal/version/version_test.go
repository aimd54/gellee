// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package version

import (
	"runtime/debug"
	"testing"
)

const commit = "9b0cb1794dead5a673c148c0da46ca70d5f8e4b4"

func built(v, revision string) *debug.BuildInfo {
	return &debug.BuildInfo{
		Main:     debug.Module{Version: v},
		Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: revision}},
	}
}

func TestResolve(t *testing.T) {
	for name, c := range map[string]struct {
		linkVersion, linkCommit string
		info                    *debug.BuildInfo
		want                    Info
	}{
		"stamped by go":              {"", "", built("v0.5.0+dirty", commit), Info{"v0.5.0+dirty", commit}},
		"link time wins":             {"v0.6.0", "abc", built("v0.5.0", commit), Info{"v0.6.0", "abc"}},
		"link time without a commit": {"v0.6.0", "", built("v0.5.0", commit), Info{"v0.6.0", ""}},
		"devel":                      {"", "", built("(devel)", ""), Info{}},
		"empty module version":       {"", "", built("", commit), Info{}},
		"no build info":              {"", "", nil, Info{}},
	} {
		if got := resolve(c.linkVersion, c.linkCommit, c.info); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestString(t *testing.T) {
	for want, i := range map[string]Info{
		"v0.5.0 (9b0cb1794dea)": {"v0.5.0", commit},
		"v0.5.0 (9b0)":          {"v0.5.0", "9b0"},
		"v0.5.0":                {"v0.5.0", ""},
		"unknown":               {},
	} {
		if got := i.String(); got != want {
			t.Errorf("%+v: %q, want %q", i, got, want)
		}
	}
}

// Each pair is ordered: the first is older, and the reverse is not.
func TestOlder(t *testing.T) {
	for _, p := range [][2]string{
		{"v0.4.0", "v0.5.0"},
		{"v0.9.0", "v0.10.0"},
		{"v0.5.0", "v0.5.1"},
		{"v0.5.0", "v1.0.0"},
		{"v0.5.0", "v0.5.1-0.20261226205709-aee27acf171c"},
		{"v0.5.1-0.20261226205709-aee27acf171c", "v0.5.1"},
		{"v0.5.1-0.20261226205709-ffffffffffff", "v0.5.1-0.20261227000000-000000000000"},
		{"v0.4.0+dirty", "v0.5.0"},
	} {
		if !Older(p[0], p[1]) {
			t.Errorf("%s is not older than %s", p[0], p[1])
		}
		if Older(p[1], p[0]) {
			t.Errorf("%s is older than %s", p[1], p[0])
		}
	}
}

func TestOlderIsFalseWithoutAnOrder(t *testing.T) {
	for _, p := range [][2]string{
		{"v0.5.0", "v0.5.0"},
		{"v0.5.0", "v0.5.0+dirty"},
		{"", "v0.5.0"},
		{"dev", "v0.5.0"},
		{"0.4.0", "v0.5.0"},
		{"v0.4", "v0.5.0"},
		{"v0.-4.0", "v0.5.0"},
		{"v0.0.0-20261226205709-aee27acf171c", "v0.5.0"},
	} {
		if Older(p[0], p[1]) || Older(p[1], p[0]) {
			t.Errorf("%q and %q are ordered", p[0], p[1])
		}
	}
}
