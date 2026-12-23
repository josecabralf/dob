package lexer

import (
	"strings"
	"testing"
)

func texts(tokens []Token) string {
	var out []string
	for _, t := range tokens {
		out = append(out, t.Text)
	}
	return strings.Join(out, " ")
}

func TestLexText(t *testing.T) {
	tests := []struct{ name, sql, want string }{
		{"folds unquoted names only", `Users "Users" ÉCOLE`, `users Users École`},
		{"undoubles quotes in names", `"a""b"`, `a"b`},
		{"doubled quote in string", `'it''s; -- x' a`, `'it''s; -- x' a`},
		{"backslash escapes only in E strings", `E'a\'b' 'a\' b`, `E'a\'b' 'a\' b`},
		{"dollar quoting", `$$ a; $x$ ' $$ $x$ $$ ; $x$ b`, `$$ a; $x$ ' $$ $x$ $$ ; $x$ b`},
		{"dollar inside a name", `a$b$ c`, `a$b$ c`},
		{"parameter is not a dollar quote", `$1 + $2`, `$ 1 + $ 2`},
		{"nested block comment", `a /* x /* ; */ ' */ b`, `a b`},
		{"comment right after an operator", "a >--x\n b", `a > b`},
		{"carriage return ends a comment", "a -- x\r b", `a b`},
		{"cast", `a::int[1:2]`, `a :: int [ 1 : 2 ]`},
		{"number", `.5 1.25 a.b`, `.5 1.25 a . b`},
		{"cut to 63 bytes", strings.Repeat("a", 70), strings.Repeat("a", 63)},
		{"cut keeps characters whole", strings.Repeat("a", 62) + "éb", strings.Repeat("a", 62)},
		{"cut counts the name, not its quotes", `"` + strings.Repeat(`""`, 63) + `"`, strings.Repeat(`"`, 63)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tokens, err := Lex(tt.sql)
			if err != nil {
				t.Fatal(err)
			}
			if got := texts(tokens); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestStringValue(t *testing.T) {
	const sql = `E'\x41\u0042\103 \uD83D\uDE00 \n\'\q'`
	tokens, err := Lex(sql)
	if err != nil {
		t.Fatal(err)
	}
	got, isString := tokens[0].StringValue()
	if want := "ABC 😀 \n'q"; !isString || got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLexPosition(t *testing.T) {
	tokens, err := Lex("a\n'x\ny' b(\r\n c")
	if err != nil {
		t.Fatal(err)
	}
	want := []Token{
		{Kind: Word, Text: "a", Raw: "a", Line: 1},
		{Kind: String, Text: "'x\ny'", Raw: "'x\ny'", Line: 2, Spaced: true},
		{Kind: Word, Text: "b", Raw: "b", Line: 3, Spaced: true},
		{Kind: Symbol, Text: "(", Raw: "(", Line: 3},
		{Kind: Word, Text: "c", Raw: "c", Line: 4, Spaced: true},
	}
	if len(tokens) != len(want) {
		t.Fatalf("got %d tokens, want %d", len(tokens), len(want))
	}
	for i := range want {
		if tokens[i] != want[i] {
			t.Errorf("token %d: got %+v, want %+v", i, tokens[i], want[i])
		}
	}
}

func TestLexComments(t *testing.T) {
	tests := []struct{ name, sql, want string }{
		{"above", "-- one\n--   two\na b", "a above[one two]"},
		{"block comment above", "/**\n * one\n * two\n */\na", "a above[one two]"},
		{"trail on the comma", "a INT, -- x\nb", ", trail[x]"},
		{"trail and above stay apart", "a, -- x\n-- y\nb", ", trail[x]; b above[y]"},
		{"trail inside a definition", "a /* x */ INT -- y\n)", "a trail[x]; int trail[y]"},
		{"trail after a string of several lines", "'a\nb' -- x", "'a\nb' trail[x]"},
		{"two trails", "a /* x */ -- y", "a trail[x y]"},
		{"blank line below the block", "-- x\n\na", ""},
		{"blank line inside the block", "-- x\n \t\r\n-- y\na", "a above[y]"},
		{"goose marker", "-- x\n-- +goose StatementBegin\n-- y\na", "a above[y]"},
		{"sql-migrate marker", "-- x\n-- +migrate Up\na", ""},
		{"dbmate marker", "-- x\n-- migrate:up\na", ""},
		{"empty comment line", "-- x\n--\n-- y\na", "a above[x y]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tokens, err := Lex(tt.sql)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, token := range tokens {
				comments := ""
				if token.CommentAbove != "" {
					comments += " above[" + token.CommentAbove + "]"
				}
				if token.CommentAfter != "" {
					comments += " trail[" + token.CommentAfter + "]"
				}
				if comments != "" {
					got = append(got, token.Text+comments)
				}
			}
			if got := strings.Join(got, "; "); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestLexUnclosed(t *testing.T) {
	tests := []struct{ sql, want string }{
		{"a\n'x\ny", "2: this string never closes"},
		{"a\n\nE'x\\'", "3: this string never closes"},
		{"a\n$x$ $$\n", "2: this string never closes"},
		{"\"x\n", "1: this quoted name never closes"},
		{"a\n/* /* */\nb", "2: this comment never closes"},
	}
	for _, tt := range tests {
		_, err := Lex(tt.sql)
		if err == nil || err.Error() != tt.want {
			t.Errorf("%q: got error %v, want %s", tt.sql, err, tt.want)
		}
	}
}

func TestStatements(t *testing.T) {
	tokens, err := Lex("a b;; CREATE RULE r DO (x; y); -- why\nc")
	if err != nil {
		t.Fatal(err)
	}
	statements := Statements(tokens)
	var got []string
	for _, s := range statements {
		got = append(got, texts(s))
	}
	want := "a b|create rule r do ( x ; y )|c"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %s, want %s", strings.Join(got, "|"), want)
	}
	rule := statements[1]
	if trail := rule[len(rule)-1].CommentAfter; trail != "why" {
		t.Errorf("comment after the semicolon: got %q, want it on the last token", trail)
	}
}
