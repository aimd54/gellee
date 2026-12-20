// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

// Package flush sends what a checkout holds to the stores: this
// machine's memories to the memory store and the project's private
// files to the state repository. It reports what reached each remote,
// so a caller can check delivery rather than an exit status.
package flush

import (
	"strings"
	"time"

	"github.com/aimd54/gellee/internal/memories"
	"github.com/aimd54/gellee/internal/private"
)

// Options says where the stores and the project are.
type Options struct {
	StateDir     string            // checkout of the state repository
	ProjectsRoot string            // overrides projects_root of the config
	Dir          string            // a directory inside the project's checkout
	Memories     *memories.Options // nil when no memory store is set
	Timeout      time.Duration     // time allowed for a fetch or a push
	Now          time.Time
}

// Report is what reached each store.
type Report struct {
	Project  string   `json:"project"`
	Memories Memories `json:"memories"`
	State    State    `json:"state"`
}

// Memories reports the memory store.
type Memories struct {
	Configured bool   `json:"configured"`
	Delivered  bool   `json:"delivered"`
	PushedAt   string `json:"pushed_at"` // last push the remote accepted, RFC 3339
	Unpushed   int    `json:"unpushed"`  // commits missing from the remote-tracking branch
	Error      string `json:"error"`
}

// State reports the state repository and the project's private files.
type State struct {
	Delivered bool           `json:"delivered"`
	PushedAt  string         `json:"pushed_at"`
	Unpushed  int            `json:"unpushed"`
	Committed string         `json:"committed"` // the commit of the private files, empty when none was needed
	Private   private.Report `json:"private"`
	Error     string         `json:"error"`
}

// Delivered reports whether every configured store holds everything.
func (r Report) Delivered() bool {
	return (!r.Memories.Configured || r.Memories.Delivered) && r.State.Delivered
}

// Run locates the project and flushes each store. Only locating the
// project fails the run: a store that cannot be reached is reported.
func Run(o Options) (Report, error) {
	c, err := private.Locate(o.StateDir, o.ProjectsRoot, o.Dir)
	if err != nil {
		return Report{}, err
	}
	r := Report{Project: c.Key}
	if o.Memories != nil {
		r.Memories = flushMemories(*o.Memories)
	}
	r.State = flushState(c, o)
	return r, nil
}

// flushMemories syncs the store and reads back what the remote holds.
// The first error met is the one reported.
func flushMemories(o memories.Options) Memories {
	m := Memories{Configured: true}
	note := func(err error) {
		if err != nil && m.Error == "" {
			m.Error = reason(err)
		}
	}
	res, err := memories.Sync(o)
	note(err)
	if err == nil && res.Unreachable {
		m.Error = "the remote did not answer"
	}
	if err == nil && res.PushErr != nil {
		m.Error = "push: " + reason(res.PushErr)
	}
	pushed, _, err := memories.Health(o)
	note(err)
	m.PushedAt = pushed
	m.Unpushed, err = memories.Unpushed(o)
	note(err)
	m.Delivered = m.Error == "" && m.PushedAt != "" && m.Unpushed == 0
	return m
}

// reason puts an error on one line: what the remote said, else git's
// status line of a refused branch, else the error's first line.
func reason(err error) string {
	first, rest, _ := strings.Cut(err.Error(), "\n")
	var said []string
	refused := ""
	for line := range strings.Lines(rest) {
		line = strings.TrimSpace(line)
		if text, ok := strings.CutPrefix(line, "remote:"); ok {
			if text = strings.TrimSpace(text); text != "" {
				said = append(said, text)
			}
		} else if refused == "" && strings.HasPrefix(line, "! [") {
			refused = strings.TrimPrefix(line, "! ")
		}
	}
	switch {
	case len(said) > 0:
		return "remote: " + strings.Join(said, "; ")
	case refused != "":
		return refused
	}
	return strings.TrimSuffix(first, ":")
}
