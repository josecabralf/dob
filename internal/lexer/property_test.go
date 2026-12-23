package lexer

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"pgregory.net/rapid"
)

type literal struct{ raw, value string }

// Postgres text cannot hold NUL.
var (
	char = rapid.OneOf(
		rapid.SampledFrom([]rune("'\"\\$-/*;()aE0 é€😀\n\r\t")),
		rapid.RuneFrom(nil, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z),
	)
	text = rapid.StringOfN(char, 0, 12, -1)

	plainString = rapid.Map(text, func(value string) literal {
		return literal{"'" + strings.ReplaceAll(value, "'", "''") + "'", value}
	})
	dollarString = rapid.Custom(func(t *rapid.T) literal {
		value := text.Draw(t, "value")
		tag := rapid.SampledFrom([]string{"$", "$fn", "$_é1"}).Draw(t, "tag")
		// Postgres ends the string at the first closing tag.
		for strings.Index(value+tag+"$", tag+"$") != len(value) {
			tag += "x"
		}
		return literal{tag + "$" + value + tag + "$", value}
	})
	escapeString = rapid.Custom(func(t *rapid.T) literal {
		var all literal
		for _, part := range rapid.SliceOfN(escape, 0, 8).Draw(t, "parts") {
			all.raw += part.raw
			all.value += part.value
		}
		all.raw = rapid.SampledFrom([]string{"E'", "e'"}).Draw(t, "prefix") + all.raw + "'"
		return all
	})
	escape = rapid.OneOf(
		rapid.SampledFrom([]literal{
			{`\'`, "'"}, {`\\`, `\`}, {`\b`, "\b"}, {`\f`, "\f"}, {`\n`, "\n"}, {`\r`, "\r"}, {`\t`, "\t"},
			{`\"`, `"`}, {`\q`, "q"}, {`\é`, "é"}, {"\\\n", "\n"}, {`\xz`, "xz"},
			{`\a`, "a"}, {`\v`, "v"}, {`\x9z`, "\tz"}, {`\7z`, "\az"}, {`\501`, "A"}, {`\uD83D\uDE00`, "😀"},
		}),
		rapid.Custom(func(t *rapid.T) literal {
			value := string(char.Draw(t, "char"))
			raw := strings.NewReplacer(`'`, `''`, `\`, `\\`).Replace(value)
			if format := rapid.SampledFrom([]string{"", `\x%02x`, `\%03o`}).Draw(t, "format"); format != "" {
				raw = ""
				for _, b := range []byte(value) {
					raw += fmt.Sprintf(format, b)
				}
			}
			return literal{raw, value}
		}),
		rapid.Map(char, func(c rune) literal { return literal{fmt.Sprintf(`\U%08X`, c), string(c)} }),
	)
)

// Postgres also reads numbers such as 1e-5, and strings and names with the prefix U&, as one token.
var token = rapid.OneOf(
	tokens(Word, rapid.StringMatching(`[a-zA-Z_é日][a-zA-Z0-9_$é日]{0,5}`)),
	tokens(Quoted, rapid.Map(text, func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` })),
	tokens(String, rapid.Map(rapid.OneOf(plainString, dollarString, escapeString), func(l literal) string { return l.raw })),
	tokens(String, rapid.StringMatching(`[bB]'[01]{0,3}'|[xX]'[0-9a-f]{0,3}'|[nN]'(''|[a-z\\;]){0,3}'`)),
	tokens(Number, rapid.StringMatching(`[0-9]{1,3}(\.[0-9]{0,2})?(e[0-9])?|\.[0-9]{1,2}|0x[0-9a-f]{1,2}|1_000`)),
	tokens(Symbol, rapid.SampledFrom(strings.Fields(":: : . , [ ] = < > + - * / % ^ | & ! ~ @ # ?"))),
)

func tokens(kind Kind, raw *rapid.Generator[string]) *rapid.Generator[Token] {
	return rapid.Map(raw, func(raw string) Token { return Token{Kind: kind, Raw: raw} })
}

func drawTokens(t *rapid.T, depth int) []Token {
	var list []Token
	for range rapid.IntRange(0, 4).Draw(t, "tokens") {
		switch {
		case depth > 0 && rapid.IntRange(0, 9).Draw(t, "semicolon") == 9:
			list = append(list, Token{Kind: Symbol, Raw: ";"})
		case depth < 3 && rapid.IntRange(0, 4).Draw(t, "group") == 4:
			list = append(list, Token{Kind: Symbol, Raw: "("})
			list = append(list, drawTokens(t, depth+1)...)
			list = append(list, Token{Kind: Symbol, Raw: ")"})
		default:
			list = append(list, token.Draw(t, "token"))
		}
	}
	return list
}

func drawGap(t *rapid.T, before, after string) string {
	const separates = "(),;[]"
	atLeast := 1
	if before == "" || after == "" || strings.Contains(separates, before) || strings.Contains(separates, after) {
		atLeast = 0
	}
	gap := ""
	for range rapid.IntRange(atLeast, 3).Draw(t, "gap") {
		switch rapid.IntRange(0, 2).Draw(t, "kind of gap") {
		case 0:
			gap += rapid.StringMatching(`[ \t\n\f\v]|\r\n|\n\n`).Draw(t, "space")
		case 1:
			gap += rapid.StringMatching(`--([^\n\r]|/\*|\*/|'|"|;|\$\$){0,4}(\n|\r\n|\r)`).Draw(t, "line comment")
		case 2:
			gap += drawBlockComment(t, 0)
		}
	}
	if before == "-" && strings.HasPrefix(gap, "--") {
		return " " + gap
	}
	return gap
}

func drawBlockComment(t *rapid.T, depth int) string {
	comment := "/*"
	for range rapid.IntRange(0, 3).Draw(t, "parts") {
		if depth < 2 && rapid.Bool().Draw(t, "nested") {
			comment += drawBlockComment(t, depth+1)
			continue
		}
		comment += rapid.SampledFrom([]string{"a", "é", "'", `"`, ";", "(", "--", "$$", "\n", "\r\n", "* ", "/ "}).Draw(t, "part")
	}
	return comment + rapid.SampledFrom([]string{"*/", "**/"}).Draw(t, "end")
}

func drawScript(t *rapid.T) (string, []Token, [][]string) {
	var list []Token
	var statements [][]string
	for range rapid.IntRange(0, 4).Draw(t, "statements") {
		statement := drawTokens(t, 0)
		if len(statement) > 0 {
			statements = append(statements, raws(statement))
		}
		list = append(append(list, statement...), Token{Kind: Symbol, Raw: ";"})
	}
	if len(list) > 0 && rapid.Bool().Draw(t, "no semicolon at the end") {
		list = list[:len(list)-1]
	}
	src, before := "", ""
	for i := range list {
		gap := drawGap(t, before, list[i].Raw)
		src += gap
		list[i].Spaced = gap != ""
		list[i].Line = 1 + strings.Count(src, "\n")
		before = list[i].Raw
		src += before
	}
	src += drawGap(t, before, "") + rapid.SampledFrom([]string{"", " -- end"}).Draw(t, "end")
	return src, list, statements
}

func raws(tokens []Token) []string {
	var out []string
	for _, t := range tokens {
		out = append(out, t.Raw)
	}
	return out
}

func TestSpaceAndCommentsOnlySeparateTokens(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		src, want, _ := drawScript(t)
		got, err := Lex(src)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		for i := range got {
			got[i].Text, got[i].CommentAbove, got[i].CommentAfter = "", "", ""
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%q:\ngot  %+v\nwant %+v", src, got, want)
		}
	})
}

func TestOnlySemicolonsOutsideParenthesesSplit(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		src, _, want := drawScript(t)
		tokens, err := Lex(src)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		var got [][]string
		for _, statement := range Statements(tokens) {
			got = append(got, raws(statement))
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("%q:\ngot  %q\nwant %q", src, got, want)
		}
	})
}

func TestQuotedNameReadsBack(t *testing.T) {
	name := rapid.OneOf(
		rapid.StringOfN(char, 1, 63, 63),
		rapid.StringMatching(`[a-zA-Z_0-9][a-z0-9_$]{0,62}`),
		rapid.SampledFrom([]string{"user", "order", "table", "User", "É", `"`, strings.Repeat(`"`, 63)}),
	)
	rapid.Check(t, func(t *rapid.T) {
		want := name.Draw(t, "name")
		src := QuoteName(want)
		got, err := Lex(src)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if len(got) != 1 || got[0].Text != want || !got[0].IsName() {
			t.Fatalf("%q: got %+v, want the name %q", src, got, want)
		}
	})
}

func TestStringReadsBack(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		want := rapid.OneOf(plainString, escapeString, dollarString).Draw(t, "string")
		tokens, err := Lex(want.raw)
		if err != nil {
			t.Fatalf("%s: %v", want.raw, err)
		}
		if len(tokens) != 1 {
			t.Fatalf("%s: got tokens %q, want one", want.raw, raws(tokens))
		}
		if got, ok := tokens[0].StringValue(); !ok || got != want.value {
			t.Fatalf("%s: got %q, want %q", want.raw, got, want.value)
		}
	})
}
