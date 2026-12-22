package catalog

import (
	"slices"
	"strconv"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// indexName generates the name that Postgres gives an unnamed index.
func (c *Catalog) indexName(t *Table, def indexDef) string {
	var names []string
	for _, key := range def.keys {
		if key.column != "" {
			names = append(names, key.column)
		} else {
			names = append(names, expressionName(def.definition[key.from:key.to]))
		}
	}
	return freeName(t.Name, strings.Join(distinctNames(names), "_"), "idx", func(name string) bool {
		return c.isTaken(QName{t.Schema, name})
	})
}

// constraintName generates the name that Postgres gives an unnamed constraint.
func (c *Catalog) constraintName(t *Table, kind ConstraintKind, names []string) string {
	taken := func(name string) bool { return c.hasConstraint(QName{t.Schema, name}) }
	columns := strings.Join(names, "_")
	label := "key"
	switch kind {
	case Check:
		if len(names) != 1 {
			columns = ""
		}
		return freeName(t.Name, columns, "check", taken)
	case Foreign:
		return freeName(t.Name, columns, "fkey", taken)
	case Primary:
		columns, label = "", "pkey"
	}
	// The index of a key has the same name, so the name must be free for both.
	return freeName(t.Name, columns, label, func(name string) bool {
		return taken(name) || c.isTaken(QName{t.Schema, name})
	})
}

func (c *Catalog) hasConstraint(name QName) bool {
	named := func(con *Constraint) bool { return con.Name == name.Name }
	for _, t := range c.Tables {
		if t.Schema == name.Schema && slices.ContainsFunc(t.Constraints, named) {
			return true
		}
	}
	for _, t := range c.Types {
		if t.Schema == name.Schema && slices.ContainsFunc(t.Checks, named) {
			return true
		}
	}
	return false
}

// freeName builds first_second_label, and numbers the label until the name is free.
func freeName(first, second, label string, taken func(string) bool) string {
	name := shortenedName(first, second, label)
	for n := 1; taken(name); n++ {
		name = shortenedName(first, second, label+strconv.Itoa(n))
	}
	return name
}

// shortenedName takes bytes from the longer of the first two parts until the name fits.
func shortenedName(first, second, label string) string {
	if second != "" {
		label = "_" + label
	}
	room := lexer.MaxName - len("_") - len(label)
	a, b := len(first), len(second)
	for a+b > room {
		if a > b {
			a--
		} else {
			b--
		}
	}
	return lexer.Clip(first, a) + "_" + lexer.Clip(second, b) + label
}

// distinctNames numbers the repeated names of index columns.
func distinctNames(names []string) []string {
	var out []string
	for _, name := range names {
		distinct := name
		for n := 1; slices.Contains(out, distinct); n++ {
			suffix := strconv.Itoa(n)
			distinct = lexer.Clip(name, lexer.MaxName-len(suffix)) + suffix
		}
		out = append(out, distinct)
	}
	return out
}
