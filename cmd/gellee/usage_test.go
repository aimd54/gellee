// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// turn is one assistant line whose context is ctx tokens, all cache reads.
func turn(id string, ctx int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-11-10T10:00:00Z","message":{"id":%q,"model":"a","usage":{"input_tokens":0,"output_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d}}}`+"\n", id, ctx)
}

// writeSession writes <dir>/<id>.jsonl with the given lines and sets its
// modification time.
func writeSession(t *testing.T, dir, id string, mod time.Time, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEncodeDir(t *testing.T) {
	if got := encodeDir("/home/you/projects/oss/my_tool.v2"); got != "-home-you-projects-oss-my-tool-v2" {
		t.Fatalf("got %q", got)
	}
}

func TestUsageContextOfANamedTranscript(t *testing.T) {
	p := writeSession(t, t.TempDir(), "s1", time.Now(), turn("m1", 1000), turn("m2", 162000))
	var out, errw bytes.Buffer
	if code := run([]string{"usage", "--context", p}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if out.String() != "162000\n" {
		t.Fatalf("stdout %q", out.String())
	}
}

func TestUsageContextDefaultsToTheNewestSession(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSession(t, dir, "new", now, turn("m1", 300))
	writeSession(t, dir, "old", now.Add(-time.Hour), turn("m1", 100))
	var out, errw bytes.Buffer
	if code := run([]string{"usage", "--dir", dir, "--context"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if out.String() != "300\n" {
		t.Fatalf("stdout %q", out.String())
	}
}

func TestUsageContextFailsWithoutATranscript(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"usage", "--dir", t.TempDir(), "--context"}, &out, &errw); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errw.String(), "no transcript in") {
		t.Fatalf("stderr %q", errw.String())
	}
}

func TestUsageListsTheNewestSessionsWithTheirSubagents(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSession(t, dir, "aaaaaaaa-old", now.Add(-2*time.Hour), turn("m1", 5))
	writeSession(t, dir, "bbbbbbbb-mid", now.Add(-time.Hour), turn("m1", 40000), turn("m2", 90000))
	writeSession(t, dir, "cccccccc-new", now, turn("m1", 7))
	agents := filepath.Join(dir, "bbbbbbbb-mid", "subagents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	writeSession(t, agents, "agent-1", now, turn("a1", 2_500_000))
	var out, errw bytes.Buffer
	if code := run([]string{"usage", "--dir", dir, "--last", "2"}, &out, &errw); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	lines := strings.Split(out.String(), "\n")
	if strings.Contains(out.String(), "aaaaaaaa") {
		t.Fatalf("the oldest session is listed:\n%s", out.String())
	}
	mid := strings.Fields(lines[1])
	want := []string{"2026-11-10", "bbbbbbbb", "2", "40.0k", "90.0k", "130.0k", "0", "2", "1", "2.5M", "1"}
	if strings.Join(mid, " ") != strings.Join(want, " ") {
		t.Fatalf("row %q, want %q", mid, want)
	}
	if !strings.HasPrefix(lines[2], "2026-11-10  cccccccc") {
		t.Fatalf("newest session is not last:\n%s", out.String())
	}
	if lines[3] != "total: 2 sessions, cache rd 130.0k, cache wr 0, output 3, agent in 2.5M, agent out 1" {
		t.Fatalf("total %q", lines[3])
	}
}

func TestUsageRejectsATranscriptWithoutContext(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"usage", "some.jsonl"}, &out, &errw); code != 2 {
		t.Fatalf("exit %d", code)
	}
}
