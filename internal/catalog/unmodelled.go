package catalog

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/josecabralf/dob/internal/lexer"
)

// Unmodelled is something in the migrations that the catalog leaves out.
type Unmodelled struct {
	Object string
	Name   QName  // set if later statements can refer to it
	Table  *Table // the table it belongs to, or nil
	File   string
	Line   int // 0 for a whole file
}

func (u Unmodelled) String() string {
	at := u.File
	if u.Line > 0 {
		at += ":" + strconv.Itoa(u.Line)
	}
	if u.Table != nil {
		return fmt.Sprintf("%s: table %s: %s", at, u.Table, u.Object)
	}
	return at + ": " + u.Object
}

func (c *Catalog) list(t *Table, entries ...Unmodelled) {
	for _, u := range entries {
		u.Table = t
		c.Unmodelled = append(c.Unmodelled, u)
	}
}

func (c *Catalog) isListed(name QName) bool {
	return slices.ContainsFunc(c.Unmodelled, func(u Unmodelled) bool { return u.Name == name })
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

// removeListed drops the entry for the same object. If several functions share the name,
// it keeps them all, because nothing here compares argument types.
func (c *Catalog) removeListed(entry Unmodelled) {
	same := func(u Unmodelled) bool { return u.Object == entry.Object && u.Table == entry.Table }
	first := slices.IndexFunc(c.Unmodelled, same)
	if first >= 0 && !slices.ContainsFunc(c.Unmodelled[first+1:], same) {
		c.Unmodelled = slices.Delete(c.Unmodelled, first, first+1)
	}
}
