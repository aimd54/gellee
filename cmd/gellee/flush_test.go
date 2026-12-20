// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/aimd54/gellee/internal/flush"
	"github.com/aimd54/gellee/internal/memories"
)

// flushWorld is one machine with a state repository and a memory store,
// each cloned from a bare remote, and project alpha/fern holding one
// private file and one memory.
type flushWorld struct {
	projects, project       string
	state, stateRemote      string
	store, storeRemote, mem string
	claude                  string
}

func newFlushWorld(t *testing.T) flushWorld {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@example.invalid",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@example.invalid",
		"GELLEE_MEMORIES": "", "GELLEE_MEMORIES_BRANCH": "", "GELLEE_STATE": "", "GELLEE_PROJECTS_ROOT": "", "GELLEE_MACHINE": "",
	} {
		t.Setenv(k, v)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := flushWorld{
		projects:    filepath.Join(base, "projects"),
		project:     filepath.Join(base, "projects", "alpha", "fern"),
		state:       filepath.Join(base, "state"),
		stateRemote: filepath.Join(base, "state.git"),
		store:       filepath.Join(base, "store"),
		storeRemote: filepath.Join(base, "store.git"),
		claude:      filepath.Join(base, "claude"),
	}
	w.mem = filepath.Join(w.claude, "projects", memories.Encode(w.project), "memory")
	for _, remote := range []string{w.stateRemote, w.storeRemote} {
		gitIn(t, base, "init", "-q", "--bare", "-b", "main", remote)
	}
	gitIn(t, base, "clone", "-q", w.stateRemote, w.state)
	gitIn(t, w.state, "symbolic-ref", "HEAD", "refs/heads/main")
	gitIn(t, base, "clone", "-q", w.storeRemote, w.store)
	gitIn(t, w.store, "symbolic-ref", "HEAD", "refs/heads/main")
	writeFiles(t, map[string]string{
		filepath.Join(w.state, "config"): "roots=alpha\n",
		// A global ignore of private files, as on a developer's machine.
		filepath.Join(w.state, ".git", "info", "exclude"): "*.private.*\n",
		filepath.Join(w.project, ".gitignore"):            "*.private.md\n",
		filepath.Join(w.project, "notes.private.md"):      "notes\n",
		filepath.Join(w.mem, "one.md"):                    "one\n",
		filepath.Join(w.mem, "MEMORY.md"):                 "- [One](one.md)\n",
	})
	gitIn(t, w.state, "add", "config")
	gitIn(t, w.state, "commit", "-q", "-m", "init")
	gitIn(t, w.state, "push", "-q", "origin", "main")
	gitIn(t, w.project, "init", "-q")
	return w
}

func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for p, text := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// storeFlags are the flags that point a command at the world's store.
func (w flushWorld) storeFlags() []string {
	return []string{"--store", w.store, "--state", w.state, "--projects", w.projects,
		"--claude", w.claude, "--machine", "m1"}
}

// adopt joins the machine to the memory store.
func (w flushWorld) adopt(t *testing.T) {
	t.Helper()
	var out, errw bytes.Buffer
	if code := run(append([]string{"memories", "adopt", "--apply"}, w.storeFlags()...), &out, &errw); code != 0 {
		t.Fatalf("adopt: exit %d\n%s%s", code, out.String(), errw.String())
	}
}

// flush runs `gellee flush --json` with the world's flags, then extra,
// and decodes the report.
func (w flushWorld) flush(t *testing.T, extra ...string) (flush.Report, int) {
	t.Helper()
	args := append([]string{"flush", "--json", "--dir", w.project}, w.storeFlags()...)
	var out, errw bytes.Buffer
	code := run(append(args, extra...), &out, &errw)
	var r flush.Report
	if code == 0 || code == 1 {
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("exit %d, report %q: %v\n%s", code, out.String(), err, errw.String())
		}
	}
	return r, code
}

// remoteFile returns a file of a bare remote's main, and whether it is
// there.
func remoteFile(t *testing.T, remote, path string) (string, bool) {
	t.Helper()
	out, err := exec.Command("git", "--git-dir", remote, "show", "main:"+path).Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatalf("rev-parse %s in %s: %v", rev, dir, err)
	}
	return strings.TrimSpace(string(out))
}

// refusingHook is a pre-receive hook that gives its reason on two lines.
const refusingHook = "#!/bin/sh\necho 'gate: paths outside the project' >&2\necho 'usage/m1.jsonl' >&2\nexit 1\n"

// refusal is the one line flush reports for refusingHook.
const refusal = "remote: gate: paths outside the project; usage/m1.jsonl"

const privatePath = "private/alpha/fern/notes.private.md"

func TestFlushDeliversBothStores(t *testing.T) {
	w := newFlushWorld(t)
	w.adopt(t)
	writeFiles(t, map[string]string{filepath.Join(w.mem, "two.md"): "two\n"})

	r, code := w.flush(t)
	if code != 0 {
		t.Fatalf("exit %d: %+v", code, r)
	}
	if r.Project != "alpha/fern" || !r.Memories.Configured || !r.Memories.Delivered || !r.State.Delivered {
		t.Fatalf("report %+v", r)
	}
	if r.Memories.PushedAt == "" || r.State.PushedAt == "" || r.Memories.Unpushed != 0 || r.State.Unpushed != 0 {
		t.Fatalf("report %+v", r)
	}
	if r.State.Committed == "" || r.State.Committed != revParse(t, w.stateRemote, "main") {
		t.Fatalf("committed %q, remote main %q", r.State.Committed, revParse(t, w.stateRemote, "main"))
	}
	if got, ok := remoteFile(t, w.stateRemote, privatePath); !ok || got != "notes\n" {
		t.Fatalf("state remote %s: %q, %v", privatePath, got, ok)
	}
	if got, ok := remoteFile(t, w.storeRemote, "alpha/fern/two.md"); !ok || got != "two\n" {
		t.Fatalf("store remote two.md: %q, %v", got, ok)
	}
	if strings.Join(r.State.Private.Swept, ",") != "notes.private.md" {
		t.Fatalf("swept %v", r.State.Private.Swept)
	}
}

func TestFlushTwiceCommitsNothingAndStaysDelivered(t *testing.T) {
	w := newFlushWorld(t)
	w.adopt(t)
	if _, code := w.flush(t); code != 0 {
		t.Fatalf("first flush: exit %d", code)
	}
	before := revParse(t, w.stateRemote, "main")
	r, code := w.flush(t)
	if code != 0 || r.State.Committed != "" || !r.State.Delivered || !r.Memories.Delivered {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if after := revParse(t, w.stateRemote, "main"); after != before {
		t.Fatalf("the state remote moved from %s to %s", before, after)
	}
}

func TestFlushWithoutAStoreLeavesMemoriesOut(t *testing.T) {
	w := newFlushWorld(t)
	r, code := w.flush(t, "--store", "")
	if code != 0 || r.Memories.Configured || r.Memories.Delivered || !r.State.Delivered {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if _, ok := remoteFile(t, w.stateRemote, privatePath); !ok {
		t.Fatal("the state remote lacks the private file")
	}
}

func TestFlushStateRefusedIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	writeFiles(t, map[string]string{filepath.Join(w.stateRemote, "hooks", "pre-receive"): refusingHook})
	if err := os.Chmod(filepath.Join(w.stateRemote, "hooks", "pre-receive"), 0o700); err != nil {
		t.Fatal(err)
	}
	r, code := w.flush(t, "--store", "")
	if code != 1 || r.State.Delivered || r.State.Error != refusal || r.State.Unpushed != 1 || r.State.PushedAt != "" {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if _, ok := remoteFile(t, w.stateRemote, privatePath); ok {
		t.Fatal("the refused push reached the remote")
	}
}

// A remote that refuses without a message still names its refusal in
// git's status line of the branch.
func TestFlushStateRefusedWithoutAMessage(t *testing.T) {
	w := newFlushWorld(t)
	hook := filepath.Join(w.stateRemote, "hooks", "pre-receive")
	writeFiles(t, map[string]string{hook: "#!/bin/sh\nexit 1\n"})
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	r, code := w.flush(t, "--store", "")
	if code != 1 || !strings.Contains(r.State.Error, "(pre-receive hook declined)") || strings.Contains(r.State.Error, "\n") {
		t.Fatalf("exit %d, report %+v", code, r)
	}
}

func TestFlushRebasesOntoAMovedRemote(t *testing.T) {
	w := newFlushWorld(t)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, w.state, "clone", "-q", w.stateRemote, other)
	writeFiles(t, map[string]string{filepath.Join(other, "beta.md"): "beta\n"})
	gitIn(t, other, "add", "beta.md")
	gitIn(t, other, "commit", "-q", "-m", "other machine")
	gitIn(t, other, "push", "-q", "origin", "main")

	r, code := w.flush(t, "--store", "")
	if code != 0 || !r.State.Delivered {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	for _, p := range []string{"beta.md", privatePath} {
		if _, ok := remoteFile(t, w.stateRemote, p); !ok {
			t.Fatalf("the state remote lacks %s", p)
		}
	}
}

func TestFlushStateUnreachableIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	gitIn(t, w.state, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	r, code := w.flush(t, "--store", "")
	if code != 1 || r.State.Delivered || r.State.Error == "" || r.State.Unpushed != 1 {
		t.Fatalf("exit %d, report %+v", code, r)
	}
}

func TestFlushStateWithoutARemoteIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	gitIn(t, w.state, "remote", "remove", "origin")
	r, code := w.flush(t, "--store", "")
	if code != 1 || r.State.Delivered || !strings.Contains(r.State.Error, "no remote") {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if r.State.Committed == "" || r.State.Committed != revParse(t, w.state, "HEAD") {
		t.Fatalf("committed %q, HEAD %q", r.State.Committed, revParse(t, w.state, "HEAD"))
	}
}

func TestFlushMemoriesLockedIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	w.adopt(t)
	lockPath := filepath.Join(w.store, ".git", "gellee", "lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	r, code := w.flush(t)
	if code != 1 || r.Memories.Delivered || !strings.Contains(r.Memories.Error, "another memories command") {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if !r.State.Delivered {
		t.Fatalf("the state was not delivered: %+v", r.State)
	}
	if _, ok := remoteFile(t, w.stateRemote, privatePath); !ok {
		t.Fatal("the state remote lacks the private file")
	}
}

func TestFlushMemoriesUnreachableIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	w.adopt(t)
	gitIn(t, w.store, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	writeFiles(t, map[string]string{filepath.Join(w.mem, "two.md"): "two\n"})
	r, code := w.flush(t)
	if code != 1 || r.Memories.Delivered || r.Memories.Error == "" || r.Memories.Unpushed != 1 {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if _, ok := remoteFile(t, w.storeRemote, "alpha/fern/two.md"); ok {
		t.Fatal("two.md reached the store remote")
	}
}

func TestFlushOutsideTheRootsChangesNothing(t *testing.T) {
	w := newFlushWorld(t)
	before := revParse(t, w.state, "HEAD")
	var out, errw bytes.Buffer
	args := append([]string{"flush", "--json"}, w.storeFlags()...)
	if code := run(append(args, "--dir", t.TempDir()), &out, &errw); code != 3 {
		t.Fatalf("exit %d, want 3: %s%s", code, out.String(), errw.String())
	}
	if after := revParse(t, w.state, "HEAD"); after != before {
		t.Fatalf("the state repository moved from %s to %s", before, after)
	}
}

func TestFlushPrintsOneLinePerStore(t *testing.T) {
	w := newFlushWorld(t)
	var out, errw bytes.Buffer
	args := append([]string{"flush", "--dir", w.project}, w.storeFlags()...)
	if code := run(append(args, "--store", ""), &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out.String(), errw.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || lines[0] != "memories: not configured" ||
		!strings.HasPrefix(lines[1], "state: delivered, pushed at ") ||
		!strings.HasSuffix(lines[1], "; private: 1 swept") {
		t.Fatalf("stdout %q", out.String())
	}
}

func TestFlushMemoriesRefusedIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	w.adopt(t)
	hook := filepath.Join(w.storeRemote, "hooks", "pre-receive")
	writeFiles(t, map[string]string{hook: refusingHook})
	if err := os.Chmod(hook, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, map[string]string{filepath.Join(w.mem, "two.md"): "two\n"})
	r, code := w.flush(t)
	if code != 1 || r.Memories.Delivered || r.Memories.Error != "push: "+refusal || r.Memories.Unpushed != 1 {
		t.Fatalf("exit %d, report %+v", code, r)
	}
}

// A push that leaves no remote-tracking branch cannot be checked, so it
// is not reported as delivered.
func TestFlushUncheckablePushIsNotDelivered(t *testing.T) {
	w := newFlushWorld(t)
	gitIn(t, w.state, "config", "--unset-all", "remote.origin.fetch")
	gitIn(t, w.state, "update-ref", "-d", "refs/remotes/origin/main")
	r, code := w.flush(t, "--store", "")
	if code != 1 || r.State.Delivered || r.State.Error != "" || r.State.Unpushed == 0 {
		t.Fatalf("exit %d, report %+v", code, r)
	}
	if _, ok := remoteFile(t, w.stateRemote, privatePath); !ok {
		t.Fatal("the state remote lacks the private file")
	}
}
