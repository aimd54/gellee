// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aimd54/gellee/internal/flush"
	"github.com/aimd54/gellee/internal/memories"
	"github.com/aimd54/gellee/internal/private"
)

const flushUsage = `usage: gellee flush [flags]

Syncs this machine's memories with the memory store, sweeps the
project's private files into the state repository, commits and pushes
them, and reports what reached each remote.

Exit status: 0 when every configured store holds everything, 1 when
one does not (the report is still printed), 2 for a usage error, 3 when
the directory is not a checkout of a project in the roots.

flags:
`

func runFlush(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("flush", flag.ContinueOnError)
	fs.SetOutput(errw)
	fs.Usage = func() {
		fmt.Fprint(errw, flushUsage)
		fs.PrintDefaults()
	}
	home, _ := os.UserHomeDir()
	stateDir := fs.String("state", os.Getenv("GELLEE_STATE"), "state repository")
	projects := fs.String("projects", os.Getenv("GELLEE_PROJECTS_ROOT"), "projects root")
	dir := fs.String("dir", ".", "a directory inside the checkout")
	store := fs.String("store", os.Getenv("GELLEE_MEMORIES"), "checkout of the memory store; empty to leave memories out")
	claude := fs.String("claude", filepath.Join(home, ".claude"), "Claude Code's directory")
	machine := fs.String("machine", machineName(), "name of this machine in the memory store")
	branch := fs.String("branch", os.Getenv("GELLEE_MEMORIES_BRANCH"), "the only branch of the memory store to push to; empty for the checkout's own")
	wait := fs.Duration("timeout", time.Minute, "how long a fetch or a push may take")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *stateDir == "" {
		fmt.Fprintln(errw, "gellee: --state or GELLEE_STATE is required")
		return 2
	}
	now := time.Now()
	o := flush.Options{
		StateDir: *stateDir, ProjectsRoot: *projects, Dir: *dir,
		Timeout: *wait, Now: now,
	}
	if *store != "" {
		if *machine == "" {
			fmt.Fprintln(errw, "gellee: --machine or GELLEE_MACHINE is required with a memory store")
			return 2
		}
		o.Memories = &memories.Options{
			StoreDir: *store, StateDir: *stateDir, ProjectsRoot: *projects,
			ClaudeDir: *claude, Machine: *machine, Branch: *branch, Timeout: *wait,
			Now: now, Out: io.Discard,
		}
	}
	r, err := flush.Run(o)
	if errors.Is(err, private.ErrOutside) {
		fmt.Fprintf(errw, "gellee: %v\n", err)
		return 3
	}
	if err != nil {
		fmt.Fprintf(errw, "gellee: %v\n", err)
		return 1
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			fmt.Fprintf(errw, "gellee: %v\n", err)
			return 1
		}
	} else {
		printFlush(out, r)
	}
	if !r.Delivered() {
		return 1
	}
	return 0
}

// printFlush writes one line per store.
func printFlush(out io.Writer, r flush.Report) {
	m := r.Memories
	if m.Configured {
		fmt.Fprintf(out, "memories: %s\n", storeLine(m.Delivered, m.Error, m.PushedAt, m.Unpushed))
	} else {
		fmt.Fprintln(out, "memories: not configured")
	}
	s := r.State
	fmt.Fprintf(out, "state: %s; private: %s\n",
		storeLine(s.Delivered, s.Error, s.PushedAt, s.Unpushed), s.Private.Summary())
}

func storeLine(delivered bool, err, pushedAt string, unpushed int) string {
	if delivered {
		return "delivered, pushed at " + pushedAt
	}
	line := "not delivered"
	if err != "" {
		line += ": " + err
	}
	return fmt.Sprintf("%s; %d unpushed", line, unpushed)
}
