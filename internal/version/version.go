// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

// Package version tells which gellee a binary is and orders versions.
package version

import (
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
)

// Set with -ldflags -X by a build that has no git history to read.
var linkVersion, linkCommit string

// Info is a version and the commit it was built from. Both are empty
// when unknown.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Current is the running binary's own version.
func Current() Info {
	info, _ := debug.ReadBuildInfo()
	return resolve(linkVersion, linkCommit, info)
}

func resolve(linkVersion, linkCommit string, info *debug.BuildInfo) Info {
	if linkVersion != "" {
		return Info{Version: linkVersion, Commit: linkCommit}
	}
	if info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return Info{}
	}
	out := Info{Version: info.Main.Version}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			out.Commit = s.Value
		}
	}
	return out
}

// String is the version with its commit cut to 12 characters, or
// "unknown".
func (i Info) String() string {
	switch {
	case i.Version == "":
		return "unknown"
	case i.Commit == "":
		return i.Version
	}
	return i.Version + " (" + i.Commit[:min(12, len(i.Commit))] + ")"
}

// parse reads vMAJOR.MINOR.PATCH with an optional prerelease, dropping
// build metadata. ok is false for anything else, and for the v0.0.0
// prerelease Go stamps in a clone without tags.
func parse(v string) (numbers []int, prerelease string, ok bool) {
	v, _, _ = strings.Cut(v, "+")
	v, prerelease, _ = strings.Cut(v, "-")
	v, found := strings.CutPrefix(v, "v")
	parts := strings.Split(v, ".")
	if !found || len(parts) != 3 || (v == "0.0.0" && prerelease != "") {
		return nil, "", false
	}
	for _, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return nil, "", false
		}
		numbers = append(numbers, int(n))
	}
	return numbers, prerelease, true
}

// Older says whether a precedes b. It is false when either has no place
// in the order.
func Older(a, b string) bool {
	an, ap, aok := parse(a)
	bn, bp, bok := parse(b)
	if !aok || !bok {
		return false
	}
	if c := slices.Compare(an, bn); c != 0 {
		return c < 0
	}
	if ap == "" || bp == "" {
		return ap != "" && bp == ""
	}
	return ap < bp
}
