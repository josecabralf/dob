package catalog

import (
	"slices"
	"strconv"

	"github.com/josecabralf/dob/internal/lexer"
)

// Unmodelled is something in the migrations that the catalog leaves out.
type Unmodelled struct {
	// Kind and Name are what later statements call it. They are empty if none can refer to it.
	Kind string
	Name QName

	Object string // text to print in place of the kind and the name

	// What it belongs to, or nil.
	Table      *Table
	Type       *Type
	Column     *Column
	Constraint *Constraint
	On         QName // a listed relation

	statement []lexer.Token // to find what it uses
	File      string
	Line      int // 0 for a whole file
}

func (u Unmodelled) String() string {
	at := u.File
	if u.Line > 0 {
		at += ":" + strconv.Itoa(u.Line)
	}
	object := u.Object
	switch {
	case u.Column != nil:
		object = "column " + lexer.QuoteName(u.Column.Name) + " " + object
	case u.Constraint != nil:
		object = "constraint " + lexer.QuoteName(u.Constraint.Name) + " " + object
	case object == "":
		object = u.Kind + " " + u.Name.String()
		if u.On != (QName{}) {
			object += " on " + u.On.String()
		}
	}
	switch {
	case u.Table != nil:
		object = "table " + u.Table.String() + ": " + object
	case u.Type != nil:
		object = string(u.Type.Kind) + " " + u.Type.String() + ": " + object
	}
	return at + ": " + object
}

func (c *Catalog) list(t *Table, entries ...Unmodelled) {
	for _, u := range entries {
		u.Table = t
		c.Unmodelled = append(c.Unmodelled, u)
	}
}

// unlist removes the entries that match, and tells whether there were any.
func (c *Catalog) unlist(match func(Unmodelled) bool) bool {
	before := len(c.Unmodelled)
	c.Unmodelled = slices.DeleteFunc(c.Unmodelled, match)
	return len(c.Unmodelled) < before
}

// ownNames are the kinds of objects that can have the same name as a table.
var ownNames = lexer.WordSet("function procedure aggregate trigger policy rule constraint")

// isRelation tells whether the entry is for a relation or type with this name.
func (u Unmodelled) isRelation(name QName) bool {
	return u.Name == name && !ownNames[u.Kind]
}

func (c *Catalog) isListed(name QName) bool {
	return slices.ContainsFunc(c.Unmodelled, func(u Unmodelled) bool { return u.isRelation(name) })
}

// listedName returns the name under which a relation is listed. Postgres looks for a temporary one first.
func (c *Catalog) listedName(name QName) QName {
	if temporary := (QName{"pg_temp", name.Name}); name.Schema == "public" && c.isListed(temporary) {
		return temporary
	}
	return name
}

// excerpt prints the start of a statement or clause.
func excerpt(tokens []lexer.Token) string {
	const limit = 60
	text := (&Expr{tokens: tokens}).String()
	if len(text) <= limit {
		return text
	}
	for n := len(tokens) - 1; n > 0; n-- {
		if text = (&Expr{tokens: tokens[:n]}).String(); len(text) <= limit {
			return text + " ..."
		}
	}
	return lexer.Clip(text, limit) + " ..."
}

// owned ties a listed object to its table. Its own name then has no schema.
func (c *Catalog) owned(entry Unmodelled, owner QName) Unmodelled {
	entry.Name.Schema = ""
	entry.Table = c.findTable(owner)
	if entry.Table == nil {
		entry.On = owner
	}
	return entry
}

// removeListed drops the entry for the same object, and tells whether there was one. If several
// functions share the name, it keeps them all, because nothing here compares argument types.
func (c *Catalog) removeListed(entry Unmodelled) bool {
	same := func(u Unmodelled) bool {
		return u.Kind == entry.Kind && u.Name == entry.Name && u.Table == entry.Table && u.On == entry.On
	}
	first := slices.IndexFunc(c.Unmodelled, same)
	if first >= 0 && !slices.ContainsFunc(c.Unmodelled[first+1:], same) {
		c.Unmodelled = slices.Delete(c.Unmodelled, first, first+1)
	}
	return first >= 0
}
