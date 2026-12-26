// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"

	"github.com/aimd54/gellee/internal/version"
)

func runVersion(args []string, out, errw io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(errw, "gellee: version takes no arguments")
		return 2
	}
	fmt.Fprintf(out, "gellee %s\n", version.Current())
	return 0
}
