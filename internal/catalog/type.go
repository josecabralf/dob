package catalog

type TypeKind string

const (
	Enum      TypeKind = "enum"
	Domain    TypeKind = "domain"
	Composite TypeKind = "composite"
)

type Type struct {
	QName
	Kind   TypeKind
	Values []string  // enum only
	Fields []*Column // composite only

	// The rest is for domains.
	Base    TypeRef
	NotNull bool
	Default *Expr
	Checks  []*Constraint
}

type TypeRef struct {
	Name  QName
	Type  *Type  // nil for a built-in type and for one that no migration defines
	Mods  string // such as (10,2)
	Array bool
}

func (r TypeRef) String() string {
	name := r.Name
	if r.Type != nil {
		name = r.Type.QName
	}
	if r.Array {
		return name.String() + r.Mods + "[]"
	}
	return name.String() + r.Mods
}

func (c *Catalog) resolve(ref TypeRef) TypeRef {
	ref.Type = c.findType(ref.Name)
	return ref
}
