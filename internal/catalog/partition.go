package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type Partition struct {
	Strategy string
	Key      *Expr
}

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
	t.Incomplete = false
	t.Columns, t.Constraints, t.Indexes = nil, nil, nil
	c.relink()
	c.nameAllPartitionCopies()
}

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
	c.nameAllPartitionCopies()
	t.Incomplete = true
	c.relink()
	entry.Object = "detached from " + parent.String()
	c.list(t, entry)
	return nil
}

func (p *Partition) String() string {
	return fmt.Sprintf("partition by %s (%s)", p.Strategy, p.Key)
}
