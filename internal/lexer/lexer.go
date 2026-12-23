package lexer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type Kind int

const (
	Word Kind = iota
	Quoted
	String
	Number
	Symbol
)

type Token struct {
	Kind         Kind
	Text         string
	Raw          string
	Line         int
	Spaced       bool
	CommentAbove string
	CommentAfter string
}

// Postgres keeps this many bytes of a name.
const MaxName = 63

var migrationToolMarkers = []string{"+goose", "+migrate", "migrate:"}

type lexer struct {
	src         string
	pos         int
	line        int
	tokens      []Token
	above       []string
	spaced      bool
	lastEndLine int
}

func Lex(src string) ([]Token, error) {
	l := &lexer{src: src, line: 1}
	for l.skipSpace() {
		if err := l.next(); err != nil {
			return nil, err
		}
	}
	return l.tokens, nil
}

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
			last.CommentAfter = JoinComments(last.CommentAfter, t.CommentAfter)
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

func (l *lexer) skipSpace() bool {
	rest := strings.TrimLeft(l.src[l.pos:], " \t\r\n\f\v")
	space := len(l.src) - l.pos - len(rest)
	if space > 0 {
		l.spaced = true
		l.advance(space)
	}
	if l.line > l.lastEndLine+1 {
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
		end := strings.IndexAny(rest, "\r\n")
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
	l.lastEndLine = l.line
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
		Kind:         kind,
		Text:         text,
		Raw:          raw,
		Line:         line,
		Spaced:       l.spaced,
		CommentAbove: strings.Join(l.above, " "),
	})
	l.above = nil
	l.spaced = false
}

func (l *lexer) comment(line int, raw string) {
	l.spaced = true
	text := commentText(raw)
	for _, marker := range migrationToolMarkers {
		if strings.HasPrefix(text, marker) {
			l.above = nil
			return
		}
	}
	if text == "" {
		return
	}
	trailsLastToken := len(l.tokens) > 0 && line == l.lastEndLine && len(l.above) == 0
	if trailsLastToken {
		last := &l.tokens[len(l.tokens)-1]
		last.CommentAfter = JoinComments(last.CommentAfter, text)
		return
	}
	l.above = append(l.above, text)
}

func JoinComments(a, b string) string {
	return strings.TrimSpace(a + " " + b)
}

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

func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (t Token) Is(text string) bool {
	return t.Text == text && (t.Kind == Word || t.Kind == Symbol)
}

func (t Token) IsName() bool {
	return t.Kind == Quoted || t.Kind == Word && !reserved[t.Text]
}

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

var escapeSequence = regexp.MustCompile(
	`(?s)''|\\(u[dD][89abAB][[:xdigit:]]{2}\\u[dD][c-fC-F][[:xdigit:]]{2}|u[[:xdigit:]]{4}|U[[:xdigit:]]{8}|x[[:xdigit:]]{1,2}|[0-7]{1,3}|.)`)

var controlEscapes = map[string]string{"b": "\b", "f": "\f", "n": "\n", "r": "\r", "t": "\t"}

func unescape(s string) string {
	return escapeSequence.ReplaceAllStringFunc(s, func(sequence string) string {
		escape := sequence[1:]
		number := func(digits string, base int) rune {
			n, _ := strconv.ParseUint(digits, base, 32)
			return rune(n)
		}
		switch kind := escape[0]; {
		case controlEscapes[escape] != "":
			return controlEscapes[escape]
		case kind >= '0' && kind <= '7':
			return string([]byte{byte(number(escape, 8))})
		case len(escape) == 1:
			return escape
		case kind == 'x':
			return string([]byte{byte(number(escape[1:], 16))})
		case len(escape) == len(`uD83D\uDE00`):
			return string(utf16.DecodeRune(number(escape[1:5], 16), number(escape[7:], 16)))
		case kind == 'u', kind == 'U':
			return string(number(escape[1:], 16))
		}
		return escape
	})
}
