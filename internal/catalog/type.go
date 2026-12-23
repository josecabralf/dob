package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type TypeKind string

const (
	Enum      TypeKind = "enum"
	Domain    TypeKind = "domain"
	Composite TypeKind = "composite"
)

type Type struct {
	QName
	Kind          TypeKind
	Comment       string
	Values        []string
	ValueComments map[string]string
	Fields        []*Column

	Base    TypeRef
	NotNull bool
	Default *Expr
	Checks  []*Constraint
}

type TypeRef struct {
	Name  QName
	Type  *Type
	Mods  string
	Array bool
}

func (r TypeRef) name() QName {
	if r.Type != nil {
		return r.Type.QName
	}
	return r.Name
}

func (r TypeRef) String() string {
	if r.Array {
		return r.name().String() + r.Mods + "[]"
	}
	return r.name().String() + r.Mods
}

func (c *Catalog) resolve(ref TypeRef) TypeRef {
	ref.Type = c.findType(ref.Name)
	return ref
}

func (c *Catalog) renameType(t *Type, to QName) error {
	if to == t.QName {
		return nil
	}
	if c.findType(to) != nil || c.findTable(to) != nil {
		return existsError(to)
	}
	// Only a composite type shares its names with indexes.
	if t.Kind == Composite {
		if err := c.claim(to); err != nil {
			return err
		}
	}
	from := t.Name
	t.QName = to
	return c.errIfMentioned(from)
}

func (t *Type) addValue(value, where, neighbor string) error {
	if slices.Contains(t.Values, value) {
		return fmt.Errorf("%s already has the value '%s'", t, value)
	}
	at := len(t.Values)
	if where != "" {
		at = slices.Index(t.Values, neighbor)
		if at < 0 {
			return noValueError(t, neighbor)
		}
	}
	if where == "after" {
		at++
	}
	t.Values = slices.Insert(t.Values, at, value)
	return nil
}

func noValueError(t *Type, value string) error {
	return fmt.Errorf("%s has no value '%s'", t, value)
}

func (c *Catalog) renameValue(t *Type, from, to string) error {
	at := slices.Index(t.Values, from)
	if at < 0 {
		return noValueError(t, from)
	}
	t.Values[at] = to
	if comment, ok := t.ValueComments[from]; ok {
		t.ValueComments[to] = comment
		delete(t.ValueComments, from)
	}
	escape := func(value string) string { return strings.ReplaceAll(value, "'", "''") }
	rename := func(typ TypeRef, value *Expr) {
		if typ.Type != t || typ.Array || value == nil {
			return
		}
		if text, _ := value.tokens[0].StringValue(); text == from && (len(value.tokens) == 1 || value.tokens[1].Is("::")) {
			value.tokens = slices.Clone(value.tokens)
			value.tokens[0].Raw = "'" + escape(to) + "'"
		}
	}
	for _, table := range c.Tables {
		for _, col := range table.Columns {
			rename(col.Type, col.Default)
		}
	}
	for _, domain := range c.Types {
		rename(domain.Base, domain.Default)
	}
	return c.errIfMentioned(escape(from))
}

func (t *Type) findField(name string) *Column {
	for _, field := range t.Fields {
		if field.Name == name {
			return field
		}
	}
	return nil
}

func (t *Type) field(name string) (*Column, error) {
	if field := t.findField(name); field != nil {
		return field, nil
	}
	return nil, fmt.Errorf("attribute %q does not exist in %s", name, t)
}

func (c *Catalog) renameField(t *Type, from, to string) error {
	field, err := t.field(from)
	if err != nil {
		return err
	}
	if t.findField(to) != nil {
		return fmt.Errorf("attribute %q already exists in %s", to, t)
	}
	field.Name = to
	return c.errIfMentioned(from)
}

func (c *Catalog) addDomainCheck(t *Type, name string, check []lexer.Token) *Constraint {
	if name == "" {
		name = freeName(t.Name, "", "check", func(name string) bool {
			return c.hasConstraint(QName{t.Schema, name})
		})
	}
	con := &Constraint{Kind: Check, Name: name, Check: &Expr{tokens: check}}
	t.Checks = append(t.Checks, con)
	return con
}

func (c *Catalog) domainCheck(t *Type, name string) (*Constraint, error) {
	for _, con := range t.Checks {
		if con.Name == name {
			return con, nil
		}
	}
	mayNameNotNull := t.NotNull
	if mayNameNotNull || slices.ContainsFunc(c.Unmodelled, func(u Unmodelled) bool { return u.Type == t }) {
		return nil, errNotModelled
	}
	return nil, fmt.Errorf("constraint %q does not exist on %s", name, t)
}
