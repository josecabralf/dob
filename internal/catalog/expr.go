package catalog

import (
	"cmp"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type Expr struct {
	tokens []lexer.Token
	refs   map[int]*Column
	rows   map[int]*Table

	// Postgres reads a string as a default with the type that the column has at that time.
	literalType TypeRef
}

func (e *Expr) relinked(t *Table) *Expr {
	if e == nil {
		return nil
	}
	refs := map[int]*Column{}
	for i, col := range e.refs {
		refs[i] = cmp.Or(t.findColumn(col.Name), col)
	}
	return &Expr{tokens: e.tokens, refs: refs, rows: e.rows}
}

func newExpr(tokens []lexer.Token, t *Table) *Expr {
	if tokens == nil {
		return nil
	}
	e := &Expr{tokens: tokens, refs: map[int]*Column{}, rows: map[int]*Table{}}
	e.bind(t, 0, len(tokens))
	return e
}

// beforeOperand holds the words after which an expression continues with an operand. After any other
// word, a name is part of the syntax or of the name of a type.
var beforeOperand = lexer.WordSet(`all and any asymmetric between both by case distinct else escape for from ilike in key
	leading like or overlaps passing placing similar some symmetric then trailing value variadic when where zone`)

// bind finds the names of t's columns, and of t itself as a row, among the tokens from:to. It drops
// the table name in front of a column, as Postgres does.
func (e *Expr) bind(t *Table, from, to int) {
	for i := from; i < to; i++ {
		start := e.qualifierStart(t, i)
		token, next := e.at(i), e.at(i+1)
		isName := token.IsName() || start < i && token.Kind == lexer.Word
		isArgumentName := next.Is("=") && e.at(i+2).Is(">") && !e.at(i+2).Spaced
		isExtractField := next.Is("from") && e.at(i-2).Is("extract")
		if !isName || start < 0 || !e.operandCanStart(start) || next.Is("(") || next.Kind == lexer.String ||
			isArgumentName || isExtractField {
			continue
		}
		col := t.findColumn(token.Text)
		isAllColumns := next.Is(".") && e.at(i+2).Is("*")
		switch {
		case start == i && token.Text == t.Name && (isAllColumns || col == nil && !next.Is(".")):
			e.rows[i] = t
		case col != nil && !next.Is("."):
			e.refs[i] = col
			e.dropQualifier(start, i)
		}
	}
}

func (e *Expr) at(i int) lexer.Token {
	if i < 0 || i >= len(e.tokens) {
		return lexer.Token{}
	}
	return e.tokens[i]
}

func (e *Expr) qualifierStart(t *Table, i int) int {
	if !e.at(i - 1).Is(".") {
		return i
	}
	if e.at(i-2).Text != t.Name {
		return -1
	}
	if !e.at(i - 3).Is(".") {
		return i - 2
	}
	if e.at(i-4).Text != t.Schema {
		return -1
	}
	return i - 4
}

func (e *Expr) operandCanStart(i int) bool {
	if i == 0 {
		return true
	}
	prev := e.at(i - 1)
	switch {
	case e.refs[i-1] != nil, e.rows[i-1] != nil, prev.Is("]"), prev.Is("::"):
		return false
	case prev.Is(")"):
		return e.closesOperator(i - 1)
	case prev.Is("not"):
		return e.operandCanStart(i - 1)
	case prev.Is("to"):
		return e.at(i - 2).Is("similar")
	}
	return prev.Kind == lexer.Symbol || prev.Kind == lexer.Word && beforeOperand[prev.Text]
}

func (e *Expr) closesOperator(i int) bool {
	for i >= 0 && !e.at(i).Is("(") {
		i--
	}
	return e.at(i - 1).Is("operator")
}

func (e *Expr) dropQualifier(start, column int) {
	if start == column {
		return
	}
	e.tokens = slices.Clone(e.tokens)
	e.tokens[column].Spaced = e.tokens[start].Spaced
	clear(e.tokens[start:column])
}

func (e *Expr) uses(col *Column) bool {
	return e != nil && slices.Contains(e.columns(), col)
}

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
		switch {
		case e.refs[i] != nil:
			b.WriteString(lexer.QuoteName(e.refs[i].Name))
		case e.rows[i] != nil:
			b.WriteString(lexer.QuoteName(e.rows[i].Name))
		default:
			b.WriteString(t.Raw)
		}
	}
	return b.String()
}

func (e *Expr) changeType(from TypeRef) *Expr {
	if e == nil || e.literalType != (TypeRef{}) || len(e.tokens) != 1 {
		return e
	}
	if _, isLiteral := e.tokens[0].StringValue(); !isLiteral {
		return e
	}
	for from.Type != nil && from.Type.Kind == Domain && !from.Array {
		from = from.Type.Base
	}
	return &Expr{tokens: e.tokens, literalType: from}
}
