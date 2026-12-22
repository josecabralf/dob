package catalog

import (
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// Expr is SQL to print as the migration wrote it, except for the current names of columns.
type Expr struct {
	tokens []lexer.Token
	refs   map[int]*Column // token index to column
}

func newExpr(tokens []lexer.Token, t *Table) *Expr {
	e := &Expr{tokens: tokens, refs: map[int]*Column{}}
	e.bind(t, 0, len(tokens))
	return e
}

// notBeforeColumn holds the words that can come before a name only if it is not a column.
// They start or continue the name of a type, a collation, or an output column.
var notBeforeColumn = lexer.WordSet(":: as at bit char character collate double national time with without")

// bind finds the names of t's columns among the tokens from:to.
func (e *Expr) bind(t *Table, from, to int) {
	at := func(i int) lexer.Token {
		if i < 0 || i >= len(e.tokens) {
			return lexer.Token{}
		}
		return e.tokens[i]
	}
	for i := from; i < to; i++ {
		col := t.findColumn(e.tokens[i].Text)
		if col == nil || !e.tokens[i].IsName() {
			continue
		}
		next, prev := at(i+1), at(i-1)
		switch {
		case next.Is("("), next.Is("."), next.Kind == lexer.String && next.Text != "":
		case prev.Is(".") && at(i-2).Text != t.Name:
		case prev.Kind != lexer.Quoted && notBeforeColumn[prev.Text]:
		case next.Is("from") && at(i-2).Is("extract"):
		default:
			e.refs[i] = col
		}
	}
}

// columns returns the columns that the expression uses, in order of first use.
func (e *Expr) columns() []*Column {
	var columns []*Column
	for i := range e.tokens {
		if col := e.refs[i]; col != nil && !slices.Contains(columns, col) {
			columns = append(columns, col)
		}
	}
	return columns
}

func (e *Expr) String() string {
	var b strings.Builder
	for i, t := range e.tokens {
		if i > 0 && t.Spaced && !e.tokens[i-1].Is("(") && !t.Is(")") {
			b.WriteByte(' ')
		}
		if col := e.refs[i]; col != nil {
			b.WriteString(lexer.QuoteName(col.Name))
		} else {
			b.WriteString(t.Raw)
		}
	}
	return b.String()
}
