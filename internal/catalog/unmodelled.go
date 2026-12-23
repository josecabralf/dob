package catalog

import (
	"slices"
	"strconv"

	"github.com/josecabralf/dob/internal/lexer"
)

type Unmodelled struct {
	Kind string
	Name QName

	Object string

	Table       *Table
	Type        *Type
	Column      *Column
	Constraint  *Constraint
	ListedOwner QName

	statement []lexer.Token
	File      string
	Line      int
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
		if u.ListedOwner != (QName{}) {
			object += " on " + u.ListedOwner.String()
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

func (c *Catalog) unlist(match func(Unmodelled) bool) bool {
	before := len(c.Unmodelled)
	c.Unmodelled = slices.DeleteFunc(c.Unmodelled, match)
	return len(c.Unmodelled) < before
}

var outsideRelationNames = lexer.WordSet("function procedure aggregate trigger policy rule constraint")

func (u Unmodelled) isRelation(name QName) bool {
	return u.Name == name && !outsideRelationNames[u.Kind]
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

func (c *Catalog) owned(entry Unmodelled, owner QName) Unmodelled {
	entry.Name.Schema = ""
	entry.Table = c.findTable(owner)
	if entry.Table == nil {
		entry.ListedOwner = owner
	}
	return entry
}

func (c *Catalog) removeListed(entry Unmodelled) bool {
	same := func(u Unmodelled) bool {
		return u.Kind == entry.Kind && u.Name == entry.Name && u.Table == entry.Table && u.ListedOwner == entry.ListedOwner
	}
	first := slices.IndexFunc(c.Unmodelled, same)
	if first < 0 {
		return false
	}
	isOverloaded := slices.ContainsFunc(c.Unmodelled[first+1:], same)
	if !isOverloaded {
		c.Unmodelled = slices.Delete(c.Unmodelled, first, first+1)
	}
	return true
}
