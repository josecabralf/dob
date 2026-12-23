package lexer

import "strings"

var reserved = WordSet(`all analyse analyze and any array as asc asymmetric both case cast check collate column
	constraint create current_catalog current_date current_role current_time current_timestamp current_user default
	deferrable desc distinct do else end except false fetch for foreign from grant group having in initially intersect
	into lateral leading limit localtime localtimestamp not null offset on only or order placing primary references
	returning select session_user some symmetric system_user table then to trailing true union unique user using
	variadic when where window with`)

// Postgres accepts these without quotes only as the name of a type or a function.
var typeOrFunctionOnly = WordSet(`authorization binary collation concurrently cross current_schema freeze full ilike inner is
	isnull join left like natural notnull outer overlaps right similar tablesample verbose`)

func WordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

func QuoteName(name string) string {
	plain := name != "" && !isDigit(name[0]) && !reserved[name] && !typeOrFunctionOnly[name] && name == foldCase(name) &&
		spanEnd(name, func(c byte) bool { return isLetter(c) || isDigit(c) }) == len(name)
	if plain {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
