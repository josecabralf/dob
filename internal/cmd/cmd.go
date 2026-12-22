// Package cmd is the command line of dob.
package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/josecabralf/dob/internal/config"
	"github.com/josecabralf/dob/internal/mermaid"
	"github.com/josecabralf/dob/internal/migrations"
)

const usage = `usage: dob [-c dob.yaml]
       dob DIR...

dob folds PostgreSQL migrations into one mermaid diagram of the schema.
It reads the migration directories that the config file names, or the ones
given as arguments, in the order given.
`

// Do returns the exit code.
func Do(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dob", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	configPath := flags.String("c", "dob.yaml", "")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 1
	}
	if flags.NArg() > 0 && flags.NFlag() > 0 {
		fmt.Fprintln(stderr, "dob: use either -c or directories, not both")
		flags.Usage()
		return 1
	}
	cfg := config.Config{Migrations: flags.Args()}
	var err error
	if flags.NArg() == 0 {
		cfg, err = config.Read(*configPath)
	}
	if err != nil {
		fmt.Fprintln(stderr, "dob:", err)
		return 1
	}
	c, dirs, err := migrations.ReadDirs(cfg.Migrations)
	if err == nil {
		err = mermaid.Render(stdout, c, dirs)
	}
	if err != nil {
		fmt.Fprintln(stderr, "dob:", err)
		return 1
	}
	return 0
}
