// Package cmd is the command line of dob.
package cmd

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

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
	if err := generate(*configPath, flags.Args(), stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "dob:", err)
		return 1
	}
	return 0
}

// generate renders the whole diagram before it writes, so an error leaves the previous file as it was.
func generate(configPath string, args []string, stdout, stderr io.Writer) error {
	cfg := config.Config{Migrations: args}
	if len(args) == 0 {
		var err error
		if cfg, err = config.Read(configPath); err != nil {
			return err
		}
	}
	c, dirs, err := migrations.ReadDirs(cfg.Migrations)
	if err != nil {
		return err
	}
	typeWarnings, typesErr := c.DescribeTypes(cfg.Types)
	relationWarnings, relationsErr := c.AddRelations(cfg.Relations)
	if err := cmp.Or(typesErr, relationsErr); err != nil {
		return fmt.Errorf("%s: %w", configPath, err)
	}
	for _, warning := range slices.Concat(typeWarnings, relationWarnings) {
		fmt.Fprintln(stderr, "dob: warning:", warning)
	}
	var out bytes.Buffer
	if err := mermaid.Render(&out, c, dirs); err != nil {
		return err
	}
	if size := mermaid.BlockSize(out.String()); size > mermaid.Limit {
		const text = "dob: warning: the diagram has %d characters, and mermaid draws at most %d by default\n"
		fmt.Fprintf(stderr, text, size, mermaid.Limit)
	}
	if cfg.Out != "" {
		return os.WriteFile(cfg.Out, out.Bytes(), 0o644)
	}
	_, err = stdout.Write(out.Bytes())
	return err
}
