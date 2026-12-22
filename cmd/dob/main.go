// Command dob folds PostgreSQL migration files into one mermaid diagram.
package main

import (
	"os"

	"github.com/josecabralf/dob/internal/cmd"
)

func main() {
	os.Exit(cmd.Do(os.Args[1:], os.Stdout, os.Stderr))
}
