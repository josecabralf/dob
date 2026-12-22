package catalog

import "fmt"

type Partition struct {
	Strategy string // range, list, or hash
	Key      *Expr
}

func (p *Partition) String() string {
	return fmt.Sprintf("partition by %s (%s)", p.Strategy, p.Key)
}
