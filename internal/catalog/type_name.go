package catalog

import (
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// typePhrases are the type names of several words. A longer phrase comes before its start.
var typePhrases = []struct{ words, name string }{
	{"double precision", "double precision"},
	{"national character varying", "varchar"},
	{"national char varying", "varchar"},
	{"nchar varying", "varchar"},
	{"character varying", "varchar"},
	{"char varying", "varchar"},
	{"national character", "char"},
	{"national char", "char"},
	{"bit varying", "varbit"},
	{"interval year to month", "interval year to month"},
	{"interval day to hour", "interval day to hour"},
	{"interval day to minute", "interval day to minute"},
	{"interval day to second", "interval day to second"},
	{"interval hour to minute", "interval hour to minute"},
	{"interval hour to second", "interval hour to second"},
	{"interval minute to second", "interval minute to second"},
	{"interval year", "interval year"},
	{"interval month", "interval month"},
	{"interval day", "interval day"},
	{"interval hour", "interval hour"},
	{"interval minute", "interval minute"},
	{"interval second", "interval second"},
}

// typeAliases gives each built-in type one name.
var typeAliases = map[string]string{
	"int": "integer", "int4": "integer", "int8": "bigint", "int2": "smallint",
	"bool": "boolean", "float8": "double precision", "float4": "real",
	"decimal": "numeric", "dec": "numeric", "character": "char", "nchar": "char",
}

var serialTypes = map[string]string{
	"serial": "integer", "serial4": "integer", "bigserial": "bigint", "serial8": "bigint",
	"smallserial": "smallint", "serial2": "smallint",
}

var builtinTypes = lexer.WordSet(`integer bigint smallint boolean real float numeric char varchar text bpchar name bit varbit
	bytea date time timetz timestamp timestamptz interval uuid json jsonb jsonpath xml money inet cidr macaddr macaddr8
	point line lseg box path polygon circle tsvector tsquery int4range int8range numrange tsrange tstzrange daterange
	int4multirange int8multirange nummultirange tsmultirange tstzmultirange datemultirange oid oidvector pg_lsn
	pg_snapshot txid_snapshot refcursor regclass regcollation regconfig regdictionary regnamespace regoper regoperator
	regproc regprocedure regrole regtype cid tid xid xid8 aclitem`)

func (p *parser) typ() (TypeRef, error) {
	var ref TypeRef
	for _, phrase := range typePhrases {
		if p.accept(phrase.words) {
			ref.Name = QName{"pg_catalog", phrase.name}
			break
		}
	}
	if ref.Name.Name == "" {
		start := p.pos
		name, err := p.qname()
		if err != nil {
			return TypeRef{}, err
		}
		alias, ok := typeAliases[name.Name]
		switch {
		case p.tokens[start].Kind == lexer.Quoted && name.Name == "char":
			name = QName{"pg_catalog", `"char"`}
		case p.pos-start > 1 && name.Schema != "pg_catalog":
		case ok:
			name = QName{"pg_catalog", alias}
		case builtinTypes[name.Name]:
			name.Schema = "pg_catalog"
		}
		ref.Name = name
	}
	if p.at("(") {
		mods, err := p.group()
		if err != nil {
			return TypeRef{}, err
		}
		for _, t := range mods {
			ref.Mods += t.Raw
		}
		ref.Mods = "(" + ref.Mods + ")"
	}
	if ref.Name.Schema == "pg_catalog" {
		p.finishBuiltin(&ref)
	}
	if p.accept("array") {
		ref.Array = true
	}
	for p.accept("[") {
		if !p.done() && p.tokens[p.pos].Kind == lexer.Number {
			p.pos++
		}
		if err := p.expect("]"); err != nil {
			return TypeRef{}, err
		}
		ref.Array = true
	}
	return ref, nil
}

// finishBuiltin applies what follows the name of a built-in type and what Postgres assumes without it.
func (p *parser) finishBuiltin(ref *TypeRef) {
	switch ref.Name.Name {
	case "time", "timestamp":
		if p.accept("with time zone") {
			ref.Name.Name += "tz"
		} else {
			p.accept("without time zone")
		}
	case "char", "bit":
		if ref.Mods == "" {
			ref.Mods = "(1)"
		}
	case "float":
		// float(1) to float(24) are real.
		digits := strings.Trim(ref.Mods, "()")
		ref.Name.Name = "double precision"
		if len(digits) == 1 || len(digits) == 2 && digits <= "24" {
			ref.Name.Name = "real"
		}
		ref.Mods = ""
	}
}
