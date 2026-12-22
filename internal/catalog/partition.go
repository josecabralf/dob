package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type Partition struct {
	Strategy string // range, list, or hash
	Key      *Expr
}

// attachPartition makes t share the columns of the parent. It lists what t has and the parent does not.
func (c *Catalog) attachPartition(parent, t *Table, bound *Expr, entry Unmodelled) {
	shared := parent.root().parts()
	for _, part := range t.parts() {
		if !slices.Contains(shared, part) {
			entry.Object = part
			c.list(t, entry)
		}
	}
	t.Parent = parent
	t.Bound = bound
	t.Partial = false
	t.Columns, t.Constraints, t.Indexes = nil, nil, nil
	c.relink()
}

// parts describes the columns, constraints, and indexes of a table.
func (t *Table) parts() []string {
	var parts []string
	for _, col := range t.Columns {
		facts := col.Facts()
		if col.NotNull {
			facts = append([]string{"not null"}, facts...)
		}
		parts = append(parts, "column "+lexer.QuoteName(col.Name)+" "+strings.Join(facts, ", "))
	}
	for _, con := range t.Constraints {
		part := con.String()
		if con.Ref != nil {
			part += " references " + con.Ref.String()
		}
		parts = append(parts, part)
	}
	for _, index := range t.Indexes {
		parts = append(parts, index.String())
	}
	return parts
}

// detachPartition copies the columns. The entry says that the constraints and indexes are not known.
func (c *Catalog) detachPartition(parent *Table, name QName, entry Unmodelled) error {
	t, err := c.table(name)
	if err != nil {
		return err
	}
	if t.Parent != parent {
		return fmt.Errorf("%s is not a partition of %s", t, parent)
	}
	for _, col := range t.root().Columns {
		own := *col
		if own.Identity != Serial {
			own.Identity = ""
		}
		t.Columns = append(t.Columns, &own)
	}
	t.Parent = nil
	t.Bound = nil
	t.Partial = true
	c.relink()
	entry.Object = "detached from " + parent.String()
	c.list(t, entry)
	return nil
}

func (p *Partition) String() string {
	return fmt.Sprintf("partition by %s (%s)", p.Strategy, p.Key)
}
