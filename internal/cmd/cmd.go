// Package cmd is the command line of dob.
package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/josecabralf/dob/internal/mermaid"
	"github.com/josecabralf/dob/internal/migrations"
)

const usage = `usage: dob DIR...

dob folds the PostgreSQL migrations in each directory, in the order given,
and prints one mermaid diagram of the schema.
`

// Do returns the exit code.
func Do(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dob", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 1
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return 1
	}
	c, dirs, err := migrations.ReadDirs(flags.Args())
	if err == nil {
		err = mermaid.Render(stdout, c, dirs)
	}
	if err != nil {
		fmt.Fprintln(stderr, "dob:", err)
		return 1
	}
	return 0
}
