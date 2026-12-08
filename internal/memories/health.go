// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package memories

import (
	"path/filepath"
	"strconv"
)

// Health returns when this machine last pushed to the store, empty
// before its first push, and how many versions a conflict set aside for
// it. It reads nothing else from the checkout and never memory text.
func Health(o Options) (pushed string, setAside int, err error) {
	if err := o.checkout(); err != nil {
		return "", 0, err
	}
	if o.readState("synced") == "" {
		return "", 0, ErrNotAdopted
	}
	setAside, err = countFiles(filepath.Join(o.StoreDir, "orphans", o.Machine, "conflicts"))
	if err != nil {
		return "", 0, err
	}
	return o.readState("pushed"), setAside, nil
}

// Unpushed counts the commits of the checkout's branch missing from its
// remote-tracking branch, or all of them before the branch reaches the
// remote.
func Unpushed(o Options) (int, error) {
	if err := o.checkout(); err != nil {
		return 0, err
	}
	r := o.repo()
	branch, err := r.git("symbolic-ref", "--short", "HEAD")
	if err != nil {
		return 0, err
	}
	span := "HEAD"
	if r.has("refs/remotes/origin/" + branch) {
		span = "origin/" + branch + "..HEAD"
	}
	n, err := r.git("rev-list", "--count", span)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(n)
}
