package catalog

import (
	"cmp"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// Expr is SQL to print as the migration wrote it, except for the current names of columns.
type Expr struct {
	tokens []lexer.Token
	refs   map[int]*Column // token index to column
}

func (e *Expr) relinked(t *Table) *Expr {
	if e == nil {
		return nil
	}
	refs := map[int]*Column{}
	for i, col := range e.refs {
		refs[i] = cmp.Or(t.findColumn(col.Name), col)
	}
	return &Expr{tokens: e.tokens, refs: refs}
}

// newExpr returns nil if there are no tokens.
func newExpr(tokens []lexer.Token, t *Table) *Expr {
	if tokens == nil {
		return nil
	}
	e := &Expr{tokens: tokens, refs: map[int]*Column{}}
	e.bind(t, 0, len(tokens))
	return e
}

// notBeforeColumn holds the words that can come before a name only if it is not a column.
// They start or continue the name of a type, a collation, or an output column.
var notBeforeColumn = lexer.WordSet(":: as at bit char character collate double national time with without")

// bind finds the names of t's columns among the tokens from:to. It drops the table name in front of
// a column, as Postgres does.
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
			if prev.Is(".") {
				e.dropQualifier(t, i)
			}
		}
	}
}

// dropQualifier empties the tokens of the table name before the column at i.
func (e *Expr) dropQualifier(t *Table, i int) {
	start := i - 2
	if start >= 2 && e.tokens[start-1].Is(".") && e.tokens[start-2].Text == t.Schema {
		start -= 2
	}
	e.tokens = slices.Clone(e.tokens)
	e.tokens[i].Spaced = e.tokens[start].Spaced
	clear(e.tokens[start:i])
}

func (e *Expr) uses(col *Column) bool {
	return e != nil && slices.Contains(e.columns(), col)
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
	var prev lexer.Token
	for i, t := range e.tokens {
		if t.Raw == "" {
			continue
		}
		if b.Len() > 0 && t.Spaced && !prev.Is("(") && !t.Is(")") {
			b.WriteByte(' ')
		}
		prev = t
		if col := e.refs[i]; col != nil {
			b.WriteString(lexer.QuoteName(col.Name))
		} else {
			b.WriteString(t.Raw)
		}
	}
	return b.String()
}
