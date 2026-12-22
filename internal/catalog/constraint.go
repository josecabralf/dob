package catalog

import (
	"errors"
	"fmt"
	"slices"

	"github.com/josecabralf/dob/internal/lexer"
)

type ConstraintKind string

const (
	Primary ConstraintKind = "primary key"
	Unique  ConstraintKind = "unique"
	Foreign ConstraintKind = "foreign key"
	Check   ConstraintKind = "check"
)

type Constraint struct {
	Kind    ConstraintKind
	Name    string
	Columns []*Column   // for a check, the columns that its expression uses
	Ref     *ForeignRef // foreign key only
	Check   *Expr       // check only
}

type ForeignRef struct {
	Table              *Table
	Columns            []*Column
	OnDelete, OnUpdate string // "" for no action
}

func (t *Table) primaryKey() *Constraint {
	for _, con := range t.Constraints {
		if con.Kind == Primary {
			return con
		}
	}
	return nil
}

// mergeKeys puts the primary key first and drops each key that repeats an earlier one,
// as Postgres does within one CREATE TABLE.
func mergeKeys(keys []constraintDef) []constraintDef {
	slices.SortStableFunc(keys, func(a, b constraintDef) int {
		switch {
		case a.kind == b.kind:
			return 0
		case a.kind == Primary:
			return -1
		}
		return 1
	})
	var merged []constraintDef
	for _, key := range keys {
		i := slices.IndexFunc(merged, func(prior constraintDef) bool {
			return slices.Equal(prior.columns, key.columns) && slices.Equal(prior.include, key.include) &&
				slices.EqualFunc(prior.listed, key.listed, func(a, b Unmodelled) bool { return a.Object == b.Object })
		})
		if i < 0 {
			merged = append(merged, key)
		} else if merged[i].name == "" {
			merged[i].name = key.name
		}
	}
	return merged
}

// addConstraint adds a constraint, or lists it if it needs something that dob could not read.
func (c *Catalog) addConstraint(t *Table, def constraintDef) error {
	con, err := c.newConstraint(t, def)
	if errors.Is(err, errNotModelled) {
		c.list(t, def.source)
		return nil
	}
	if err != nil {
		return err
	}
	if con.Kind == Primary {
		for _, col := range con.Columns {
			col.NotNull = true
		}
	}
	t.Constraints = append(t.Constraints, con)
	for _, u := range def.listed {
		u.Object = fmt.Sprintf("constraint %s %s", lexer.QuoteName(con.Name), u.Object)
		c.list(t, u)
	}
	return nil
}

func (c *Catalog) newConstraint(t *Table, def constraintDef) (*Constraint, error) {
	con := &Constraint{Kind: def.kind, Name: def.name}
	columns, err := t.columns(def.columns)
	if err != nil {
		return nil, err
	}
	con.Columns = columns
	included, err := t.columns(def.include)
	if err != nil {
		return nil, err
	}
	switch def.kind {
	case Check:
		con.Check = newExpr(def.check, t)
		con.Columns = con.Check.columns()
	case Foreign:
		con.Ref, err = c.newForeignRef(t, def)
		if err != nil {
			return nil, err
		}
	}
	if con.Name == "" {
		con.Name = c.constraintName(t, con, included)
	}
	return con, nil
}

func (c *Catalog) newForeignRef(t *Table, def constraintDef) (*ForeignRef, error) {
	target, err := c.table(def.refTable)
	if errors.Is(err, errNotModelled) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%s references %s, which no earlier migration creates", t, def.refTable)
	}
	ref := &ForeignRef{Table: target, OnDelete: def.onDelete, OnUpdate: def.onUpdate}
	if def.refColumns != nil {
		ref.Columns, err = target.columns(def.refColumns)
		return ref, err
	}
	key := target.root().primaryKey()
	if key == nil && target.root().Partial {
		return nil, errNotModelled
	}
	if key == nil {
		return nil, fmt.Errorf("%s references %s, which has no primary key", t, target)
	}
	ref.Columns = key.Columns
	return ref, nil
}

// IsUnique tells whether a key covers some or all of the columns.
func (t *Table) IsUnique(columns []*Column) bool {
	covered := func(key []*Column) bool {
		return !slices.ContainsFunc(key, func(col *Column) bool { return !slices.Contains(columns, col) })
	}
	for _, con := range t.Constraints {
		if (con.Kind == Primary || con.Kind == Unique) && covered(con.Columns) {
			return true
		}
	}
	for _, index := range t.Indexes {
		if index.Unique && index.Where == nil && covered(index.Columns) {
			return true
		}
	}
	return false
}
