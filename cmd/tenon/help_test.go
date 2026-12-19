package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
)

// -h on a command with a kind or a subcommand prints its help, as the
// other commands do, instead of an error about the kind.
func TestHelpOnCommandsWithKinds(t *testing.T) {
	for _, args := range [][]string{{"cert", "-h"}, {"gen", "-h"}, {"new", "-h"}, {"cert", "--help"}} {
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), args, &stdout, &stderr)
		if !errors.Is(err, flag.ErrHelp) {
			t.Errorf("%v: err = %v, want flag.ErrHelp", args, err)
		}
		if !strings.Contains(stderr.String(), "Usage: tenon "+args[0]) {
			t.Errorf("%v: no usage:\n%s", args, stderr.String())
		}
	}
}
