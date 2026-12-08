// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package memories

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// session is a world whose m1 has joined the store on main, holding
// one memory of alpha/fern, and whose m2 is a fresh clone that pushes
// to releve/s1. While the gate is on, the forge refuses every ref but
// releve/s1.
type session struct {
	a, b  machine
	forge string
}

func newSession(t *testing.T) session {
	t.Helper()
	a, b := world(t)
	forge := git(t, b.o.StoreDir, "remote", "get-url", "origin")
	hook := "#!/bin/sh\n[ -e \"$GIT_DIR/gated\" ] || exit 0\n" +
		"while read -r old new ref; do\n" +
		"  [ \"$ref\" = refs/heads/releve/s1 ] || { echo \"refused $ref\"; exit 1; }\n" +
		"done\n"
	must(t, os.WriteFile(filepath.Join(forge, "hooks", "pre-receive"), []byte(hook), 0o700))
	a.write("alpha/fern", "one.md", "one\n")
	a.write("alpha/fern", "MEMORY.md", "- [One](one.md) - first\n")
	a.adopt()
	s := session{a: a, b: b, forge: forge}
	s.reclone()
	s.b.o.Branch = "releve/s1"
	s.gate(true)
	return s
}

// reclone replaces m2's checkout with a fresh clone of the forge.
func (s *session) reclone() {
	s.b.t.Helper()
	must(s.b.t, os.RemoveAll(s.b.o.StoreDir))
	git(s.b.t, filepath.Dir(s.b.o.StoreDir), "clone", "-q", s.forge, s.b.o.StoreDir)
}

func (s session) gate(on bool) {
	s.b.t.Helper()
	p := filepath.Join(s.forge, "gated")
	if on {
		must(s.b.t, os.WriteFile(p, nil, 0o600))
	} else {
		must(s.b.t, os.Remove(p))
	}
}

// at is the content of a file on a branch of the forge, or "" when it
// is not there.
func (s session) at(branch, path string) string {
	out, err := exec.Command("git", "-C", s.forge, "show", branch+":"+path).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func (s session) head(branch string) string {
	return git(s.b.t, s.forge, "rev-parse", "refs/heads/"+branch)
}

func TestASessionAdoptsOntoItsBranchFromTheDefaultBranch(t *testing.T) {
	s := newSession(t)
	main := s.head("main")
	s.b.adopt()
	if got := git(t, s.b.o.StoreDir, "symbolic-ref", "--short", "HEAD"); got != "releve/s1" {
		t.Fatalf("the checkout is on %q", got)
	}
	if got := s.at("releve/s1", "alpha/fern/one.md"); got != "one\n" {
		t.Fatalf("releve/s1 holds %q for one.md", got)
	}
	if got := s.b.read("alpha/fern", "one.md"); got != "one\n" {
		t.Fatalf("m2 holds %q", got)
	}
	if got := s.head("main"); got != main {
		t.Fatalf("main moved from %s to %s", main, got)
	}
}

func TestASessionSyncTakesInWhatTheDefaultBranchGained(t *testing.T) {
	s := newSession(t)
	s.b.adopt()
	s.gate(false)
	s.a.write("alpha/fern", "two.md", "two\n")
	s.a.sync()
	main := s.head("main")
	s.gate(true)

	s.b.write("alpha/fern", "b.md", "b\n")
	if res := s.b.sync(); res.PushErr != nil {
		t.Fatalf("push: %v", res.PushErr)
	}
	if got := s.b.read("alpha/fern", "two.md"); got != "two\n" {
		t.Fatalf("m2 holds %q for two.md", got)
	}
	if got := s.at("releve/s1", "alpha/fern/b.md"); got != "b\n" {
		t.Fatalf("releve/s1 holds %q for b.md", got)
	}
	if got := s.head("main"); got != main {
		t.Fatalf("main moved from %s to %s", main, got)
	}
}

func TestAnInterruptedSessionSyncReturnsToItsBranch(t *testing.T) {
	s := newSession(t)
	s.b.adopt()
	s.b.sync()
	main := s.head("main")
	// Both branches are local, and the remote's HEAD names main.
	git(t, s.b.o.StoreDir, "rev-parse", "--verify", "-q", "refs/heads/main")
	git(t, s.b.o.StoreDir, "checkout", "-q", "--detach", s.b.o.readState("synced"))
	must(t, os.WriteFile(filepath.Join(s.b.o.StoreDir, "alpha/fern/stray.md"), []byte("stray\n"), 0o600))
	s.b.write("alpha/fern", "three.md", "three\n")

	if res := s.b.sync(); res.PushErr != nil {
		t.Fatalf("push: %v", res.PushErr)
	}
	if got := git(t, s.b.o.StoreDir, "symbolic-ref", "--short", "HEAD"); got != "releve/s1" {
		t.Fatalf("the checkout is on %q", got)
	}
	if got := s.at("releve/s1", "alpha/fern/three.md"); got != "three\n" {
		t.Fatalf("releve/s1 holds %q for three.md", got)
	}
	if got := s.at("releve/s1", "alpha/fern/stray.md"); got != "" {
		t.Fatalf("releve/s1 holds the leftover %q", got)
	}
	if got := s.head("main"); got != main {
		t.Fatalf("main moved from %s to %s", main, got)
	}
}

func TestASessionResumedOnANewCloneContinuesItsBranch(t *testing.T) {
	s := newSession(t)
	s.b.adopt()
	s.b.write("alpha/fern", "b.md", "b\n")
	s.b.sync()
	before := s.head("releve/s1")

	s.reclone()
	s.b.adopt()
	if got := git(t, s.b.o.StoreDir, "symbolic-ref", "--short", "HEAD"); got != "releve/s1" {
		t.Fatalf("the checkout is on %q", got)
	}
	git(t, s.forge, "merge-base", "--is-ancestor", before, "refs/heads/releve/s1")
	if got := s.at("releve/s1", "alpha/fern/b.md"); got != "b\n" {
		t.Fatalf("releve/s1 holds %q for b.md", got)
	}
}

func TestAnAdoptPlanOnASessionLeavesTheCheckoutAlone(t *testing.T) {
	s := newSession(t)
	s.b.write("alpha/fern", "b.md", "b\n")
	plan, err := Adopt(s.b.o, false)
	must(t, err)
	if len(plan) == 0 {
		t.Fatal("the plan is empty")
	}
	if got := git(t, s.b.o.StoreDir, "symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Fatalf("the plan moved the checkout to %q", got)
	}
}
