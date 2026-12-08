// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package flush

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aimd54/gellee/internal/private"
)

// repo runs git in the checkout of the state repository.
type repo struct {
	dir     string
	timeout time.Duration
}

func (r repo) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", r.dir}, args...)...) //nolint:gosec // fixed binary; arguments are refs and paths of the state repository
	// A flush runs unattended: a credential prompt must fail, not wait.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// git runs a local command.
func (r repo) git(args ...string) (string, error) {
	return r.run(context.Background(), args...)
}

// net runs a command that talks to the remote, within the timeout.
func (r repo) net(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	_, err := r.run(ctx, args...)
	return err
}

// flushState sweeps the project's private files, commits them, pushes
// the state repository and reads back what its remote holds. The first
// error met is the one reported; each step still runs after an error.
func flushState(c private.Checkout, o Options) State {
	s := State{}
	note := func(err error) {
		if err != nil && s.Error == "" {
			s.Error = firstLine(err)
		}
	}
	r := repo{dir: c.State, timeout: o.Timeout}
	var err error
	s.Private, err = private.Sweep(c)
	note(err)
	s.Committed, err = commitPrivate(r, c.Key)
	note(err)
	note(push(r, o.Now))
	s.PushedAt, err = r.pushedAt()
	note(err)
	s.Unpushed, err = r.unpushed()
	note(err)
	s.Delivered = s.Error == "" && s.PushedAt != "" && s.Unpushed == 0
	return s
}

// commitPrivate commits the project's private directory, and nothing
// else, when it differs from HEAD. It returns the new commit, or "".
func commitPrivate(r repo, key string) (string, error) {
	dir := "private/" + key
	if _, err := os.Stat(filepath.Join(r.dir, filepath.FromSlash(dir))); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	// Private files match a global ignore on most machines.
	if _, err := r.git("add", "-f", "--", dir); err != nil {
		return "", err
	}
	if _, err := r.git("diff", "--cached", "--quiet", "--", dir); err == nil {
		return "", nil
	}
	if _, err := r.git("commit", "-q", "-s", "-m", "chore("+key+"): private files", "--", dir); err != nil {
		return "", err
	}
	return r.git("rev-parse", "HEAD")
}

// push sends the branch to origin. A refusal gets one rebase onto the
// remote and a second push, never a force. A push that arrives records
// its time.
func push(r repo, now time.Time) error {
	remotes, err := r.git("remote")
	if err != nil {
		return err
	}
	if remotes == "" {
		return errors.New("the state repository has no remote")
	}
	branch, err := r.git("symbolic-ref", "--short", "HEAD")
	if err != nil {
		return err
	}
	ref := "HEAD:refs/heads/" + branch
	if err := r.net("push", "-q", "origin", ref); err != nil {
		if perr := r.net("pull", "-q", "--rebase", "--autostash", "origin", branch); perr != nil {
			_, _ = r.git("rebase", "--abort")
			return err
		}
		if err := r.net("push", "-q", "origin", ref); err != nil {
			return err
		}
	}
	path, err := r.pushedPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
}

// pushedPath is the file recording the last push, inside the git
// directory so it never shows in the working tree.
func (r repo) pushedPath() (string, error) {
	return r.git("rev-parse", "--path-format=absolute", "--git-path", "gellee/pushed")
}

// pushedAt is the recorded time of the last push, empty before the first.
func (r repo) pushedAt() (string, error) {
	path, err := r.pushedPath()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path) //nolint:gosec // a fixed name inside the git directory
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

// unpushed counts the commits of the branch missing from its
// remote-tracking branch, or all of them before the branch reaches the
// remote.
func (r repo) unpushed() (int, error) {
	branch, err := r.git("symbolic-ref", "--short", "HEAD")
	if err != nil {
		return 0, err
	}
	span := "HEAD"
	if _, err := r.git("rev-parse", "--verify", "-q", "refs/remotes/origin/"+branch); err == nil {
		span = "origin/" + branch + "..HEAD"
	}
	n, err := r.git("rev-list", "--count", span)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(n)
}
