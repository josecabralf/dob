// Package lexer splits PostgreSQL source into tokens.
package lexer

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Kind int

const (
	Word   Kind = iota // unquoted name or keyword
	Quoted             // name in double quotes
	String
	Number
	Symbol // punctuation, or one character of an operator
)

// Token carries its own comments, so the parser never searches for them.
type Token struct {
	Kind   Kind
	Text   string // name as Postgres stores it, or source text
	Raw    string // source text
	Line   int
	Spaced bool   // whitespace or a comment came before it
	Above  string // comment block directly above
	Trail  string // comment after it on the same line
}

// Postgres keeps this many bytes of a name.
const MaxName = 63

// markers start the comments that migration tools read. They end a comment block.
var markers = []string{"+goose", "+migrate", "migrate:"}

type lexer struct {
	src    string
	pos    int
	line   int
	tokens []Token
	above  []string // comment block that may belong to the next token
	spaced bool
	ended  int // line where the last token or comment ended
}

// Lex splits SQL into tokens. Its errors start with the line number.
func Lex(src string) ([]Token, error) {
	l := &lexer{src: src, line: 1}
	for l.skipSpace() {
		if err := l.next(); err != nil {
			return nil, err
		}
	}
	return l.tokens, nil
}

// Statements splits tokens at each semicolon outside parentheses.
func Statements(tokens []Token) [][]Token {
	var statements [][]Token
	var current []Token
	depth := 0
	for _, t := range tokens {
		if t.Kind == Symbol {
			switch t.Text {
			case "(":
				depth++
			case ")":
				depth--
			}
		}
		if t.Kind != Symbol || t.Text != ";" || depth > 0 {
			current = append(current, t)
			continue
		}
		if len(current) > 0 {
			last := &current[len(current)-1]
			last.Trail = JoinComments(last.Trail, t.Trail)
			statements = append(statements, current)
		}
		current = nil
		depth = 0
	}
	if len(current) > 0 {
		statements = append(statements, current)
	}
	return statements
}

// skipSpace moves to the next token or comment. It returns false at the end.
func (l *lexer) skipSpace() bool {
	rest := strings.TrimLeft(l.src[l.pos:], " \t\r\n\f\v")
	space := len(l.src) - l.pos - len(rest)
	if space > 0 {
		l.spaced = true
		l.advance(space)
	}
	if l.line > l.ended+1 {
		l.above = nil
	}
	return rest != ""
}

func (l *lexer) advance(n int) string {
	text := l.src[l.pos : l.pos+n]
	l.pos += n
	l.line += strings.Count(text, "\n")
	return text
}

func (l *lexer) next() error {
	rest := l.src[l.pos:]
	line := l.line
	switch {
	case strings.HasPrefix(rest, "--"):
		end := strings.IndexByte(rest, '\n')
		if end < 0 {
			end = len(rest)
		}
		l.comment(line, l.advance(end))
	case strings.HasPrefix(rest, "/*"):
		end := blockCommentEnd(rest)
		if end < 0 {
			return fmt.Errorf("%d: this comment never closes", line)
		}
		l.comment(line, l.advance(end))
	default:
		kind, end := scan(rest)
		if end < 0 && kind == Quoted {
			return fmt.Errorf("%d: this quoted name never closes", line)
		}
		if end < 0 {
			return fmt.Errorf("%d: this string never closes", line)
		}
		l.token(line, kind, l.advance(end))
	}
	l.ended = l.line
	return nil
}

func (l *lexer) token(line int, kind Kind, raw string) {
	text := raw
	switch kind {
	case Word:
		text = Clip(foldCase(raw), MaxName)
	case Quoted:
		text = Clip(strings.ReplaceAll(raw[1:len(raw)-1], `""`, `"`), MaxName)
	}
	l.tokens = append(l.tokens, Token{
		Kind:   kind,
		Text:   text,
		Raw:    raw,
		Line:   line,
		Spaced: l.spaced,
		Above:  strings.Join(l.above, " "),
	})
	l.above = nil
	l.spaced = false
}

func (l *lexer) comment(line int, raw string) {
	l.spaced = true
	text := commentText(raw)
	for _, marker := range markers {
		if strings.HasPrefix(text, marker) {
			l.above = nil
			return
		}
	}
	if text == "" {
		return
	}
	// A comment block above starts on a line of its own.
	if len(l.tokens) > 0 && line == l.ended && len(l.above) == 0 {
		last := &l.tokens[len(l.tokens)-1]
		last.Trail = JoinComments(last.Trail, text)
		return
	}
	l.above = append(l.above, text)
}

func JoinComments(a, b string) string {
	return strings.TrimSpace(a + " " + b)
}

// commentText removes the comment signs and puts the text on one line.
func commentText(raw string) string {
	if strings.HasPrefix(raw, "--") {
		return strings.Join(strings.Fields(strings.TrimLeft(raw, "-")), " ")
	}
	var words []string
	for _, line := range strings.Split(raw[2:len(raw)-2], "\n") {
		words = append(words, strings.Fields(strings.TrimLeft(line, " \t*"))...)
	}
	return strings.Join(words, " ")
}

// scan returns the kind and length of the token that s starts with.
// The length is -1 if the token never closes.
func scan(s string) (Kind, int) {
	c := s[0]
	switch {
	case c == '"':
		return Quoted, quoteEnd(s, 0, false)
	case c == '\'':
		return String, quoteEnd(s, 0, false)
	case len(s) > 1 && s[1] == '\'' && strings.IndexByte("eEbBxXnN", c) >= 0:
		return String, quoteEnd(s, 1, c == 'e' || c == 'E')
	case isLetter(c):
		return Word, spanEnd(s, func(c byte) bool { return isLetter(c) || isDigit(c) || c == '$' })
	case isDigit(c), c == '.' && len(s) > 1 && isDigit(s[1]):
		return Number, spanEnd(s, func(c byte) bool { return isLetter(c) || isDigit(c) || c == '.' })
	case c == '$':
		if tag := dollarTag(s); tag != "" {
			end := strings.Index(s[len(tag):], tag)
			if end < 0 {
				return String, -1
			}
			return String, end + 2*len(tag)
		}
	case strings.HasPrefix(s, "::"):
		return Symbol, 2
	}
	return Symbol, 1
}

// quoteEnd returns the index after the quote that closes the one at s[open].
func quoteEnd(s string, open int, backslash bool) int {
	quote := s[open]
	for i := open + 1; i < len(s); i++ {
		switch {
		case backslash && s[i] == '\\':
			i++
		case s[i] != quote:
		case i+1 < len(s) && s[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}
	return -1
}

// dollarTag returns the opening tag of a dollar-quoted string, or "".
func dollarTag(s string) string {
	end := 1 + spanEnd(s[1:], func(c byte) bool { return isLetter(c) || isDigit(c) })
	if end == len(s) || s[end] != '$' || isDigit(s[1]) {
		return ""
	}
	return s[:end+1]
}

// blockCommentEnd returns the index after the block comment that s starts with. Block comments nest.
func blockCommentEnd(s string) int {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch s[i : i+2] {
		case "/*":
			depth++
			i++
		case "*/":
			depth--
			i++
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func spanEnd(s string, in func(byte) bool) int {
	for i := range len(s) {
		if !in(s[i]) {
			return i
		}
	}
	return len(s)
}

func isLetter(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// foldCase lowers ASCII letters only, as Postgres does in a UTF-8 database.
func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Clip shortens s to at most n bytes and keeps its characters whole.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Is tells whether the token is this keyword or symbol.
func (t Token) Is(text string) bool {
	return t.Text == text && (t.Kind == Word || t.Kind == Symbol)
}

// IsName tells whether the token can name a column or a table.
func (t Token) IsName() bool {
	return t.Kind == Quoted || t.Kind == Word && !reserved[t.Text]
}

// StringValue returns the value of a string.
func (t Token) StringValue() (string, bool) {
	if t.Kind != String {
		return "", false
	}
	switch raw := t.Raw; raw[0] {
	case '\'':
		return strings.ReplaceAll(raw[1:len(raw)-1], "''", "'"), true
	case '$':
		tag := dollarTag(raw)
		return raw[len(tag) : len(raw)-len(tag)], true
	case 'e', 'E':
		return unescape(raw[2 : len(raw)-1]), true
	}
	return "", false
}

// unescape decodes the inside of a string with the prefix E.
func unescape(s string) string {
	var b strings.Builder
	for s != "" {
		if strings.HasPrefix(s, "''") {
			b.WriteByte('\'')
			s = s[2:]
			continue
		}
		value, multibyte, tail, err := strconv.UnquoteChar(s, '\'')
		switch {
		case err != nil:
			// Postgres takes the character after an unknown escape as it is.
			s = strings.TrimPrefix(s, `\`)
			_, size := utf8.DecodeRuneInString(s)
			b.WriteString(s[:size])
			s = s[size:]
			continue
		case multibyte:
			b.WriteRune(value)
		default:
			b.WriteByte(byte(value))
		}
		s = tail
	}
	return b.String()
}
