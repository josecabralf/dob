package lexer

import "strings"

var reserved = WordSet(`all analyse analyze and any array as asc asymmetric both case cast check collate column
	constraint create current_catalog current_date current_role current_time current_timestamp current_user default
	deferrable desc distinct do else end except false fetch for foreign from grant group having in initially intersect
	into lateral leading limit localtime localtimestamp not null offset on only or order placing primary references
	returning select session_user some symmetric system_user table then to trailing true union unique user using
	variadic when where window with`)

// WordSet returns the words that the text consists of.
func WordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// QuoteName writes a name as SQL needs it.
func QuoteName(name string) string {
	plain := name != "" && !isDigit(name[0]) && !reserved[name] && name == foldCase(name) &&
		spanEnd(name, func(c byte) bool { return isLetter(c) || isDigit(c) }) == len(name)
	if plain {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
