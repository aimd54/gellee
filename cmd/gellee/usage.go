// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aimd54/gellee/internal/transcript"
)

const usageUsage = `usage: gellee usage [--dir DIR] [--last N]
       gellee usage --context [TRANSCRIPT]

Without --context: one row per session in DIR, the newest last, then
totals and the tool results of the main threads by size.
With --context: the context of the last turn of TRANSCRIPT, or of the
newest session in DIR, in tokens.

DIR defaults to Claude Code's transcript directory for the current
directory.
`

// session is the usage of one session's own transcript and its
// subagents.
type session struct {
	id         string
	main       transcript.Usage
	agents     int
	agentIn    int64 // input, cache writes and cache reads
	agentOut   int64
	modTime    time.Time
	transcript string
}

// encodeDir is the name Claude Code gives a working directory's
// transcript directory: every character outside [A-Za-z0-9] becomes "-".
func encodeDir(dir string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '-'
	}, dir)
}

func runUsage(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("usage", flag.ContinueOnError)
	fs.SetOutput(errw)
	fs.Usage = func() { fmt.Fprint(errw, usageUsage) }
	dir := fs.String("dir", "", "transcript directory of one working directory")
	last := fs.Int("last", 10, "sessions to list, newest first; 0 lists all")
	context := fs.Bool("context", false, "print the context of the last turn")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 || (fs.NArg() == 1 && !*context) {
		fs.Usage()
		return 2
	}
	if *dir == "" && fs.NArg() == 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(errw, "gellee: %v\n", err)
			return 1
		}
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(errw, "gellee: %v\n", err)
			return 1
		}
		*dir = filepath.Join(home, ".claude", "projects", encodeDir(wd))
	}
	if *context {
		path := fs.Arg(0)
		if path == "" {
			sessions, err := readSessions(*dir, false)
			if err != nil {
				fmt.Fprintf(errw, "gellee: %v\n", err)
				return 1
			}
			if len(sessions) == 0 {
				fmt.Fprintf(errw, "gellee: no transcript in %s\n", *dir)
				return 1
			}
			path = sessions[len(sessions)-1].transcript
		}
		u, err := readUsage(path)
		if err != nil {
			fmt.Fprintf(errw, "gellee: %v\n", err)
			return 1
		}
		fmt.Fprintln(out, u.LastContext)
		return 0
	}
	sessions, err := readSessions(*dir, true)
	if err != nil {
		fmt.Fprintf(errw, "gellee: %v\n", err)
		return 1
	}
	if *last > 0 && len(sessions) > *last {
		sessions = sessions[len(sessions)-*last:]
	}
	printUsage(out, sessions)
	return 0
}

func readUsage(path string) (transcript.Usage, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript named by the user or found in the transcript directory
	if err != nil {
		return transcript.Usage{}, err
	}
	defer func() { _ = f.Close() }()
	return transcript.ReadUsage(f)
}

// readSessions lists the sessions in dir, oldest first by modification
// time. With parse unset only the paths and times are filled.
func readSessions(dir string, parse bool) ([]session, error) {
	mains, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var sessions []session
	for _, p := range mains {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		s := session{id: strings.TrimSuffix(filepath.Base(p), ".jsonl"), modTime: fi.ModTime(), transcript: p}
		if parse {
			if s.main, err = readUsage(p); err != nil {
				return nil, err
			}
			agents, err := filepath.Glob(filepath.Join(dir, s.id, "subagents", "*.jsonl"))
			if err != nil {
				return nil, err
			}
			for _, a := range agents {
				u, err := readUsage(a)
				if err != nil {
					return nil, err
				}
				s.agents++
				s.agentIn += u.Input + u.CacheWrite + u.CacheRead
				s.agentOut += u.Output
			}
		}
		sessions = append(sessions, s)
	}
	slices.SortStableFunc(sessions, func(a, b session) int {
		return cmp.Or(a.modTime.Compare(b.modTime), strings.Compare(a.id, b.id))
	})
	return sessions, nil
}

// size prints a token or byte count with k or M.
func size(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprint(n)
	}
}

func printUsage(out io.Writer, sessions []session) {
	fmt.Fprintf(out, "%-10s  %-8s  %5s  %9s  %7s  %8s  %8s  %7s  %6s  %8s  %9s\n",
		"date", "session", "turns", "first ctx", "max ctx", "cache rd", "cache wr", "output", "agents", "agent in", "agent out")
	var rd, wr, output, agentIn, agentOut int64
	tools := map[string]transcript.ToolResults{}
	for _, s := range sessions {
		u := s.main
		day := "?"
		if !u.First.IsZero() {
			day = u.First.In(time.Local).Format("2006-01-02")
		}
		id := s.id
		if len(id) > 8 {
			id = id[:8]
		}
		fmt.Fprintf(out, "%-10s  %-8s  %5d  %9s  %7s  %8s  %8s  %7s  %6d  %8s  %9s\n",
			day, id, u.Turns, size(u.FirstContext), size(u.MaxContext), size(u.CacheRead),
			size(u.CacheWrite), size(u.Output), s.agents, size(s.agentIn), size(s.agentOut))
		rd += u.CacheRead
		wr += u.CacheWrite
		output += u.Output
		agentIn += s.agentIn
		agentOut += s.agentOut
		for name, t := range u.Tools {
			sum := tools[name]
			sum.Calls += t.Calls
			sum.Bytes += t.Bytes
			tools[name] = sum
		}
	}
	fmt.Fprintf(out, "total: %d sessions, cache rd %s, cache wr %s, output %s, agent in %s, agent out %s\n",
		len(sessions), size(rd), size(wr), size(output), size(agentIn), size(agentOut))
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(tools[b].Bytes, tools[a].Bytes), strings.Compare(a, b))
	})
	if len(names) == 0 {
		return
	}
	fmt.Fprintln(out, "\ntool results, main threads:")
	for _, name := range names[:min(len(names), 12)] {
		t := tools[name]
		fmt.Fprintf(out, "%-32s  %7sB  %5d calls  %7sB each\n", name, size(t.Bytes), t.Calls, size(t.Bytes/int64(t.Calls)))
	}
}
