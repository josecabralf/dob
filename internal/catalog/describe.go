package catalog

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// DescribeTypes keeps the descriptions from the config. It returns a warning for each type that
// does not need one.
func (c *Catalog) DescribeTypes(types map[string]string) (warnings []string, err error) {
	c.Described = map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(types)) {
		path := dottedName(key)
		if len(path) != 1 && len(path) != 2 {
			return nil, fmt.Errorf("types: %s is not the name of a type", key)
		}
		name := qualified(path)
		text := strings.Join(strings.Fields(types[key]), " ")
		switch {
		case text == "":
			return nil, fmt.Errorf("types: %s has no description", key)
		case c.Described[name.String()] != "":
			return nil, fmt.Errorf("types: %s is listed twice", key)
		case c.findType(name) != nil, c.findTable(name) != nil: // a table is also a type
			warnings = append(warnings, fmt.Sprintf("types: ignored %s, because a migration defines it", key))
		default:
			c.Described[name.String()] = text
		}
	}
	return warnings, nil
}

// dottedName splits a name from the config, which has the syntax of SQL. A reserved word needs no
// quotes. The result is nil if the text is not a name.
func dottedName(text string) []string {
	tokens, err := lexer.Lex(text)
	if err != nil || len(tokens)%2 == 0 {
		return nil
	}
	var path []string
	for i, t := range tokens {
		switch {
		case i%2 == 1 && t.Is("."):
		case i%2 == 0 && (t.Kind == lexer.Word || t.Kind == lexer.Quoted):
			path = append(path, t.Text)
		default:
			return nil
		}
	}
	return path
}
