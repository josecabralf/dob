package catalog

import (
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type parser struct {
	file   string
	tokens []lexer.Token
	pos    int
}

func (p *parser) done() bool {
	return p.pos >= len(p.tokens)
}

func (p *parser) skip() {
	p.pos = min(p.pos+1, len(p.tokens))
}

func (p *parser) at(words string) bool {
	for i, word := range strings.Fields(words) {
		if p.pos+i >= len(p.tokens) || !p.tokens[p.pos+i].Is(word) {
			return false
		}
	}
	return true
}

func (p *parser) atAny(phrases ...string) bool {
	return slices.ContainsFunc(phrases, p.at)
}

func (p *parser) accept(words string) bool {
	if !p.at(words) {
		return false
	}
	p.pos += len(strings.Fields(words))
	return true
}

func (p *parser) acceptAny(phrases ...string) string {
	for _, phrase := range phrases {
		if p.accept(phrase) {
			return phrase
		}
	}
	return ""
}

func (p *parser) expect(words string) error {
	if !p.accept(words) {
		return errNotModelled
	}
	return nil
}

func (p *parser) name() (string, error) {
	if p.done() || !p.tokens[p.pos].IsName() {
		return "", errNotModelled
	}
	p.pos++
	return p.tokens[p.pos-1].Text, nil
}

func (p *parser) path() ([]string, error) {
	first, err := p.name()
	if err != nil {
		return nil, err
	}
	path := []string{first}
	for p.accept(".") {
		// After a dot, a reserved word is a name too.
		if p.done() || p.tokens[p.pos].Kind != lexer.Word && p.tokens[p.pos].Kind != lexer.Quoted {
			return nil, errNotModelled
		}
		path = append(path, p.tokens[p.pos].Text)
		p.pos++
	}
	return path, nil
}

func (p *parser) qname() (QName, error) {
	path, err := p.path()
	if err != nil {
		return QName{}, err
	}
	return qualified(path), nil
}

func (p *parser) names() ([]string, error) {
	if err := p.expect("("); err != nil {
		return nil, err
	}
	var names []string
	for {
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		names = append(names, name)
		if p.accept(")") {
			return names, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}

func (p *parser) until(stops ...string) []lexer.Token {
	start := p.pos
	depth := 0
	for ; !p.done(); p.pos++ {
		t := p.tokens[p.pos]
		switch {
		case depth == 0 && (t.Is(",") || p.pos > start && p.atAny(stops...)):
			return p.tokens[start:p.pos]
		case t.Is("("), t.Is("["), t.Is("case"):
			depth++
		case t.Is(")"), t.Is("]"), t.Is("end"):
			if depth == 0 {
				return p.tokens[start:p.pos]
			}
			depth--
		}
	}
	return p.tokens[start:]
}

func (p *parser) group() ([]lexer.Token, error) {
	start := p.pos + 1
	if err := p.expect("("); err != nil {
		return nil, err
	}
	for p.until(); p.accept(","); p.until() {
	}
	if err := p.expect(")"); err != nil {
		return nil, err
	}
	return p.tokens[start : p.pos-1], nil
}

func commentsOn(tokens []lexer.Token) string {
	text := ""
	for _, t := range tokens {
		text = lexer.JoinComments(lexer.JoinComments(text, t.CommentAbove), t.CommentAfter)
	}
	return text
}

func (p *parser) elementComment(start int) string {
	text := commentsOn(p.tokens[start:p.pos])
	if start > 0 && p.tokens[start-1].Is(",") {
		text = lexer.JoinComments(p.tokens[start-1].CommentAbove, text)
	}
	if p.at(",") {
		text = lexer.JoinComments(text, p.tokens[p.pos].CommentAfter)
	}
	return text
}

func (p *parser) outerComment(open int) string {
	text := commentsOn(p.tokens[:min(open+1, len(p.tokens))])
	if last := p.pos - 1; last > open {
		text = lexer.JoinComments(text, p.tokens[last].CommentAfter)
	}
	if last := len(p.tokens) - 1; last >= p.pos {
		text = lexer.JoinComments(text, p.tokens[last].CommentAfter)
	}
	return text
}

func (p *parser) entry(object string) Unmodelled {
	u := Unmodelled{Object: object, statement: p.tokens, File: p.file}
	if !p.done() {
		u.Line = p.tokens[p.pos].Line
	}
	return u
}

func (p *parser) statement(kind string, name QName) Unmodelled {
	return Unmodelled{Kind: kind, Name: name, statement: p.tokens, File: p.file, Line: p.tokens[0].Line}
}

func (p *parser) owner(word string) (QName, error) {
	for !p.done() && !p.at(word) {
		p.pos++
	}
	if err := p.expect(word); err != nil {
		return QName{}, err
	}
	return p.qname()
}

func (p *parser) storage(words ...string) bool {
	if p.at("with (") {
		p.accept("with")
		_, err := p.group()
		return err == nil
	}
	if p.acceptAny(words...) == "" {
		return false
	}
	p.skip()
	return true
}

// text reads a string. Postgres joins strings that only a line break separates.
func (p *parser) text() (string, error) {
	if p.done() {
		return "", errNotModelled
	}
	text, ok := p.tokens[p.pos].StringValue()
	if !ok {
		return "", errNotModelled
	}
	for p.pos++; !p.done() && p.tokens[p.pos].Line > p.tokens[p.pos-1].Line; p.pos++ {
		more, ok := p.tokens[p.pos].StringValue()
		if !ok {
			break
		}
		text += more
	}
	return text, nil
}
