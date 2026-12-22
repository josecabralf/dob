package catalog

type Partition struct {
	Strategy string // range, list, or hash
	Key      *Expr
}
