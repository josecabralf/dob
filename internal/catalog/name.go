package catalog

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// indexName generates the name that Postgres gives an unnamed index.
func (c *Catalog) indexName(t *Table, def indexDef) string {
	var names []string
	for _, key := range def.keys {
		if key.isExpression() {
			names = append(names, expressionName(def.definition[key.from:key.to]))
		} else {
			names = append(names, key.column)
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

func (c *Catalog) nameAllPartitionCopies() {
	for _, t := range c.Tables {
		for _, con := range t.Constraints {
			c.namePartitionCopies(t, con)
		}
	}
}

func (c *Catalog) namePartitionCopies(t *Table, con *Constraint) {
	if con.Ref == nil {
		return
	}
	maps.DeleteFunc(con.partitionCopies, func(_ string, partition *Table) bool {
		return !partition.isInside(con.Ref.Table)
	})
	named := slices.Collect(maps.Values(con.partitionCopies))
	for _, partition := range c.Tables {
		if partition.isInside(con.Ref.Table) && !slices.Contains(named, partition) {
			con.partitionCopies[c.constraintName(t, Foreign, columnNames(con.Columns))] = partition
		}
	}
}

func (c *Catalog) hasConstraint(name QName) bool {
	named := func(con *Constraint) bool {
		return con.Name == name.Name || con.partitionCopies[name.Name] != nil
	}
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

func freeName(first, second, label string, taken func(string) bool) string {
	name := shortenedName(first, second, label)
	for n := 1; taken(name); n++ {
		name = shortenedName(first, second, label+strconv.Itoa(n))
	}
	return name
}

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
