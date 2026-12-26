// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aimd54/gellee/internal/version"
)

func TestVersionCommand(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"version"}, &out, &errw); code != 0 {
		t.Fatalf("exit code %d: %s", code, errw.String())
	}
	if want := "gellee " + version.Current().String() + "\n"; out.String() != want {
		t.Fatalf("stdout %q, want %q", out.String(), want)
	}
}

func TestVersionCommandTakesNoArguments(t *testing.T) {
	var out, errw bytes.Buffer
	if code := run([]string{"version", "all"}, &out, &errw); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	if out.Len() != 0 || !strings.Contains(errw.String(), "version takes no arguments") {
		t.Fatalf("stdout %q stderr %q", out.String(), errw.String())
	}
}
