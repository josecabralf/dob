package catalog

import (
	"cmp"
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
	Comment string
	Columns []*Column   // for a check, the columns that its expression uses
	Include []*Column   // key only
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

// inOrder sorts the constraints of one definition as Postgres creates them: checks, keys, foreign keys.
func inOrder(defs []constraintDef) []constraintDef {
	var checks, keys, foreign []constraintDef
	for _, d := range defs {
		switch d.kind {
		case Check:
			checks = append(checks, d)
		case Foreign:
			foreign = append(foreign, d)
		default:
			keys = append(keys, d)
		}
	}
	return slices.Concat(checks, mergeKeys(keys), foreign)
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
		if i >= 0 {
			merged[i].comment = lexer.JoinComments(merged[i].comment, key.comment)
		}
	}
	return merged
}

// addConstraint adds a constraint, or lists it if it needs something that dob could not read.
func (c *Catalog) addConstraint(t *Table, def constraintDef) error {
	def, err := c.useIndex(t, def)
	var con *Constraint
	if err == nil {
		con, err = c.newConstraint(t, def)
	}
	if errors.Is(err, errNotModelled) {
		entry := def.source
		entry.Kind = "constraint"
		entry.Name.Name = def.name
		if def.name == "" {
			entry.Name.Name = c.constraintName(t, def.kind, slices.Concat(def.columns, def.include))
		}
		if def.ofColumn {
			entry.Column = t.findColumn(def.columns[0])
		}
		c.list(t, entry)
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
		u.Constraint = con
		c.list(t, u)
	}
	return nil
}

// useIndex turns the index that USING INDEX names into the definition of a key.
func (c *Catalog) useIndex(t *Table, def constraintDef) (constraintDef, error) {
	if def.index == "" {
		return def, nil
	}
	def.name = cmp.Or(def.name, def.index)
	i := slices.IndexFunc(t.Indexes, func(index *Index) bool { return index.Name == def.index })
	if i < 0 && (t.Partial || c.isListed(QName{t.Schema, def.index})) {
		return def, errNotModelled
	}
	if i < 0 {
		return def, fmt.Errorf("index %s does not exist on %s", def.index, t)
	}
	index := t.Indexes[i]
	if slices.Contains(index.Columns, nil) {
		return def, errNotModelled
	}
	t.Indexes = slices.Delete(t.Indexes, i, i+1)
	def.comment = lexer.JoinComments(index.Comment, def.comment)
	def.columns = columnNames(index.Columns)
	for _, col := range index.Definition.columns() {
		if !slices.Contains(index.Columns, col) {
			def.include = append(def.include, col.Name)
		}
	}
	p := &parser{tokens: index.Definition.tokens}
	p.group()
	if !p.done() {
		clause := def.source
		clause.Object = excerpt(p.tokens[p.pos:])
		def.listed = append(def.listed, clause)
	}
	return def, nil
}

func (c *Catalog) newConstraint(t *Table, def constraintDef) (*Constraint, error) {
	con := &Constraint{Kind: def.kind, Name: def.name, Comment: def.comment}
	columns, err := t.columns(def.columns)
	if err != nil {
		return nil, err
	}
	con.Columns = columns
	if con.Include, err = t.columns(def.include); err != nil {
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
		con.Name = c.constraintName(t, con.Kind, slices.Concat(columnNames(con.Columns), def.include))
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

func (c *Catalog) dropConstraint(t *Table, name string, ifExists, cascade bool) error {
	con, err := c.constraint(t, name)
	if con != nil {
		return c.removeConstraint(t, con, cascade)
	}
	listed := func(u Unmodelled) bool { return u.Table == t && u.Kind == "constraint" && u.Name.Name == name }
	if c.unlist(listed) || ifExists && !errors.Is(err, errNotModelled) {
		return nil
	}
	return err
}

// constraint returns errNotModelled if the constraint can be one that dob could not read.
func (c *Catalog) constraint(t *Table, name string) (*Constraint, error) {
	for _, con := range t.Constraints {
		if con.Name == name {
			return con, nil
		}
	}
	listed := func(u Unmodelled) bool {
		return u.Table == t && u.Kind == "constraint" && (u.Name.Name == name || u.Name.Name == "")
	}
	if t.Partial || slices.ContainsFunc(c.Unmodelled, listed) {
		return nil, errNotModelled
	}
	return nil, fmt.Errorf("constraint %q does not exist on %s", name, t)
}

func (c *Catalog) validate(con *Constraint) {
	c.unlist(func(u Unmodelled) bool { return u.Constraint == con && u.Object == "not valid" })
}

func (c *Catalog) removeConstraint(t *Table, con *Constraint, cascade bool) error {
	t.Constraints = slices.DeleteFunc(t.Constraints, func(other *Constraint) bool { return other == con })
	c.unlist(func(u Unmodelled) bool { return u.Constraint == con })
	if con.Kind != Primary && con.Kind != Unique {
		return nil
	}
	return c.releaseKey(t, con.Columns, cascade)
}

// releaseKey drops the foreign keys that needed a key of t that is gone.
func (c *Catalog) releaseKey(t *Table, key []*Column, cascade bool) error {
	uses := func(ref *ForeignRef) bool { return ref.Table.root() == t && sameColumns(ref.Columns, key) }
	if !t.hasKey(key) {
		c.removeForeignKeys(uses)
		return nil
	}
	if cascade && slices.ContainsFunc(c.Tables, func(other *Table) bool {
		return slices.ContainsFunc(other.Constraints, func(con *Constraint) bool { return con.Ref != nil && uses(con.Ref) })
	}) {
		// A foreign key that used the other key stays, and nothing here knows which one it used.
		return errNotModelled
	}
	return nil
}

func (c *Catalog) removeForeignKeys(match func(*ForeignRef) bool) {
	for _, t := range c.Tables {
		t.Constraints = slices.DeleteFunc(t.Constraints, func(con *Constraint) bool {
			if con.Ref == nil || !match(con.Ref) {
				return false
			}
			c.unlist(func(u Unmodelled) bool { return u.Constraint == con })
			return true
		})
	}
}

// hasKey tells whether a foreign key can refer to these columns.
func (t *Table) hasKey(columns []*Column) bool {
	return slices.ContainsFunc(t.Constraints, func(con *Constraint) bool {
		return (con.Kind == Primary || con.Kind == Unique) && sameColumns(con.Columns, columns)
	}) || slices.ContainsFunc(t.Indexes, func(index *Index) bool {
		return index.Unique && index.Where == nil && sameColumns(index.Columns, columns)
	})
}

// sameColumns ignores the order.
func sameColumns(a, b []*Column) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(col *Column) bool { return !slices.Contains(b, col) })
}

func (c *Catalog) renameConstraint(t *Table, from, to string) error {
	con, err := c.constraint(t, from)
	if con != nil {
		con.Name = to
		return nil
	}
	for i := range c.Unmodelled {
		if u := &c.Unmodelled[i]; u.Table == t && u.Kind == "constraint" && u.Name.Name == from {
			u.Name.Name = to
			return nil
		}
	}
	return err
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

func (con *Constraint) String() string {
	if con.Kind == Check {
		return "check (" + con.Check.String() + ")"
	}
	return string(con.Kind) + " (" + QuoteNames(con.Columns) + ")"
}

func (ref *ForeignRef) String() string {
	return ref.Table.String() + " (" + QuoteNames(ref.Columns) + ")" + ref.Actions()
}

func (ref *ForeignRef) Actions() string {
	text := ""
	if ref.OnDelete != "" {
		text += ", on delete " + ref.OnDelete
	}
	if ref.OnUpdate != "" {
		text += ", on update " + ref.OnUpdate
	}
	return text
}
