// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/aimd54/gellee/internal/demo"
)

func TestRunWithoutCommandPrintsUsage(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run(nil, &out, &errw); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	if !strings.Contains(errw.String(), "usage: gellee <command>") {
		t.Fatalf("stderr: %q", errw.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"nope"}, &out, &errw); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	if !strings.Contains(errw.String(), `unknown command "nope"`) {
		t.Fatalf("stderr: %q", errw.String())
	}
}

func TestCollectCommandWritesTheSummaryFiles(t *testing.T) {
	tmp := t.TempDir()
	stateDir := filepath.Join(tmp, "state")
	if err := os.CopyFS(stateDir, os.DirFS("../../tests/fixtures/state")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(stateDir, "usage")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", stateDir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmp, "cache"))
	t.Setenv("GELLEE_COLLECT", "")
	t.Setenv("GELLEE_PROJECTS_ROOT", "/p")
	t.Setenv("GELLEE_MEMORIES", "")
	var out, errw bytes.Buffer
	code := run([]string{"collect", "--state", stateDir, "--machine", "m7", "--no-commit",
		"--transcripts", "../../tests/fixtures/transcripts"}, &out, &errw)
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, errw.String())
	}
	if !strings.Contains(out.String(), "collect: 3 transcripts, 3 parsed, 1 lines skipped, 1 usage files written") {
		t.Fatalf("stdout %q", out.String())
	}
	data, err := os.ReadFile(filepath.Join(stateDir, "usage/m7/2026-11.jsonl"))
	if err != nil || strings.Count(string(data), "\n") != 4 {
		t.Fatalf("usage file: %v\n%s", err, data)
	}
}

func TestCollectCommandTurnedOffWritesNothing(t *testing.T) {
	tmp := t.TempDir()
	stateDir := filepath.Join(tmp, "state")
	if err := os.CopyFS(stateDir, os.DirFS("../../tests/fixtures/state")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, stateDir, "init", "-q")
	gitIn(t, stateDir, "add", "-A")
	gitIn(t, stateDir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "init")
	before := revParse(t, stateDir, "HEAD")
	cache := filepath.Join(tmp, "cache")
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("GELLEE_PROJECTS_ROOT", "/p")
	t.Setenv("GELLEE_MEMORIES", "")
	t.Setenv("GELLEE_COLLECT", "off")
	var out, errw bytes.Buffer
	code := run([]string{"collect", "--state", stateDir, "--machine", "m7",
		"--transcripts", "../../tests/fixtures/transcripts"}, &out, &errw)
	if code != 0 || out.String() != "collect: turned off by GELLEE_COLLECT\n" || errw.Len() != 0 {
		t.Fatalf("code %d stdout %q stderr %q", code, out.String(), errw.String())
	}
	if after := revParse(t, stateDir, "HEAD"); after != before {
		t.Fatalf("the state repository moved from %s to %s", before, after)
	}
	status, err := exec.Command("git", "-C", stateDir, "status", "--porcelain", "--ignored").Output()
	if err != nil || len(status) != 0 {
		t.Fatalf("git status: %v\n%s", err, status)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("the cache directory was written: %v", err)
	}
}

func TestCollectCommandRejectsAnUnknownSwitch(t *testing.T) {
	t.Setenv("GELLEE_COLLECT", "fales")
	var out, errw bytes.Buffer
	if code := run([]string{"collect", "--state", t.TempDir(), "--machine", "m7"}, &out, &errw); code != 2 ||
		!strings.Contains(errw.String(), `GELLEE_COLLECT is "fales", want on or off`) {
		t.Fatalf("code %d stderr %q", code, errw.String())
	}
}

func TestCollectCommandNeedsAStateDirectory(t *testing.T) {
	t.Setenv("GELLEE_COLLECT", "")
	t.Setenv("GELLEE_STATE", "")
	var out, errw bytes.Buffer
	if code := run([]string{"collect"}, &out, &errw); code != 2 ||
		!strings.Contains(errw.String(), "--state or GELLEE_STATE is required") {
		t.Fatalf("code %d stderr %q", code, errw.String())
	}
}

func TestServeRefusesAMissingStateDirectory(t *testing.T) {
	var out, errw bytes.Buffer
	code := run([]string{"serve", "--state", filepath.Join(t.TempDir(), "nope")}, &out, &errw)
	if code != 1 || !strings.Contains(errw.String(), "gellee: config:") {
		t.Fatalf("code %d stderr %q", code, errw.String())
	}
}

func TestServeRejectsABadDate(t *testing.T) {
	var out, errw bytes.Buffer
	code := run([]string{"serve", "--state", "../../tests/fixtures/state", "--today", "soon"}, &out, &errw)
	if code != 2 || !strings.Contains(errw.String(), "--today") {
		t.Fatalf("code %d stderr %q", code, errw.String())
	}
}

func TestCollectCommandReadsTheMemoryStoreFromTheEnvironment(t *testing.T) {
	tmp := t.TempDir()
	stateDir := filepath.Join(tmp, "state")
	if err := os.CopyFS(stateDir, os.DirFS("../../tests/fixtures/state")); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", stateDir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nowhere := filepath.Join(tmp, "no-store")
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmp, "cache"))
	t.Setenv("GELLEE_COLLECT", "")
	t.Setenv("GELLEE_PROJECTS_ROOT", "/p")
	t.Setenv("GELLEE_MEMORIES", nowhere)
	var out, errw bytes.Buffer
	code := run([]string{"collect", "--state", stateDir, "--machine", "m7", "--no-commit",
		"--transcripts", "../../tests/fixtures/transcripts"}, &out, &errw)
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, errw.String())
	}
	if !strings.Contains(out.String(), "collect: memory store: "+nowhere+" is not a checkout of the memory store") {
		t.Fatalf("stdout %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(stateDir, "machines/m7.json")); err != nil {
		t.Fatal(err)
	}
}

// An address with an invalid port fails after the demo is written and
// read, so the run shows both the demo's startup and its cleanup.
func TestServeDemoIgnoresTheStateAndRemovesItsDirectory(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("GELLEE_STATE", filepath.Join(tmp, "nope"))
	var out, errw bytes.Buffer
	code := run([]string{"serve", "--demo", "--today", "2026-11-11", "--listen", "127.0.0.1:-1"}, &out, &errw)
	if code != 1 || !strings.Contains(out.String(), "gellee: serving the demo on http://127.0.0.1:-1") {
		t.Fatalf("code %d stdout %q stderr %q", code, out.String(), errw.String())
	}
	if strings.Contains(errw.String(), "config") || !strings.Contains(errw.String(), "invalid port") {
		t.Fatalf("stderr %q, want the listen error and no state error", errw.String())
	}
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("left in TMPDIR: %v", left)
	}
}

// syncBuffer is a buffer the serving goroutine writes and the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestServeDemoAnswersMarkedAndIsRemovedAfterASignal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	var out, errw syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"serve", "--demo", "--today", "2026-11-11", "--listen", addr}, &out, &errw)
	}()

	var health map[string]any
	deadline := time.Now().Add(10 * time.Second)
	for health == nil {
		if time.Now().After(deadline) {
			t.Fatalf("no health answer; stderr %q", errw.String())
		}
		resp, err := http.Get("http://" + addr + "/api/v1/health")
		if err != nil {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		var body map[string]any
		err = json.NewDecoder(resp.Body).Decode(&body)
		_ = resp.Body.Close()
		if err == nil && resp.StatusCode == http.StatusOK {
			health = body
		}
	}
	if health["demo"] != true || health["projects"] != float64(7) {
		t.Errorf("health %v, want demo true and 7 projects", health)
	}
	resp, err := http.Get("http://" + addr + "/api/v1/workers")
	if err != nil {
		t.Fatal(err)
	}
	var workers struct {
		Gellee struct{ Version string }
	}
	err = json.NewDecoder(resp.Body).Decode(&workers)
	_ = resp.Body.Close()
	if err != nil || workers.Gellee.Version != demo.Gellee.Version {
		t.Errorf("the demo's gellee is %q (%v), want %q", workers.Gellee.Version, err, demo.Gellee.Version)
	}

	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "gellee-demo-") {
		t.Fatalf("TMPDIR holds %v, want one gellee-demo- directory", entries)
	}
	if _, err := os.Stat(filepath.Join(tmp, entries[0].Name(), "config")); err != nil {
		t.Errorf("the demo directory has no config: %v", err)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code %d, stderr %q", code, errw.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no exit after the signal; stderr %q", errw.String())
	}
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("left in TMPDIR: %v", left)
	}
}
