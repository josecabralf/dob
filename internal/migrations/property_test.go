package migrations

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/testutil"
	"pgregory.net/rapid"
)

func TestOnlyRollbackLinesAreBlanked(t *testing.T) {
	const up, down = false, true
	usual := [][]bool{{up}, {up, down}}
	// The patterns are what the parser of each tool accepts.
	tools := []struct {
		name, up, down string
		orders         [][]bool
	}{
		{"goose", `--[ \t]*\+goose[ \t]+[Uu][Pp][ \t]*`, `--[ \t]*\+goose[ \t]+[Dd][Oo][Ww][Nn][ \t]*`, usual},
		{"sql-migrate", `-- \+migrate [ \t]*Up`, `-- \+migrate [ \t]*Down( notransaction)?`,
			[][]bool{{up}, {up, down}, {down, up}, {up, down, up, down}}},
		{"dbmate", `--[ \t]*migrate:up([ \t]+transaction:false)?[ \t]*`, `--[ \t]*migrate:down([ \t]+transaction:false)?[ \t]*`, usual},
		{"tern", ``, `---- create above / drop below ----`, usual},
	}
	sqlLines := rapid.SliceOfN(rapid.OneOf(
		rapid.SampledFrom([]string{"", "  ", "CREATE TABLE t (a int);", "-- Up next", "-- +goose StatementBegin", "-- +goose StatementEnd"}),
		rapid.StringMatching(`[^\n\x{feff}]{0,20}`),
	), 0, 4)
	for _, tool := range tools {
		t.Run(tool.name, rapid.MakeCheck(func(t *rapid.T) {
			var lines []string
			var rollback []bool
			for _, direction := range rapid.SampledFrom(tool.orders).Draw(t, "sections") {
				marker := tool.up
				if direction == down {
					marker = tool.down
				}
				section := append([]string{rapid.StringMatching(marker).Draw(t, "marker")}, sqlLines.Draw(t, "sql")...)
				lines = append(lines, section...)
				rollback = append(rollback, slices.Repeat([]bool{direction}, len(section))...)
			}
			src := strings.Join(lines, rapid.SampledFrom([]string{"\n", "\r\n"}).Draw(t, "line end"))
			mark := rapid.SampledFrom([]string{"", "\ufeff"}).Draw(t, "byte order mark")

			got := strings.Split(BlankRollback(mark+src), "\n")
			if len(got) != len(lines) {
				t.Fatalf("%q: got %d lines, want %d", src, len(got), len(lines))
			}
			for i, want := range strings.Split(src, "\n") {
				if rollback[i] {
					want = ""
				}
				if got[i] != want {
					t.Fatalf("%q: line %d: got %q, want %q", src, i+1, got[i], want)
				}
			}
		}))
	}
}

func TestFilesAreInNumericOrder(t *testing.T) {
	name := rapid.OneOf(
		rapid.StringMatching(`0{0,2}[0-9]{1,2}(_[a-c]{0,2})?(\.up)?\.sql`),
		rapid.StringMatching(`0{0,2}[1-9][0-9]{17,30}_[a-c]?\.sql`),
		rapid.StringMatching(`[0-9]{1,2}_[a-c]?\.go`),
		rapid.StringMatching(`[a-c_]{1,3}[0-9]?\.sql`),
	)
	number := func(name string) *big.Int {
		end := strings.IndexFunc(name, func(r rune) bool { return r < '0' || r > '9' })
		n, ok := new(big.Int).SetString(name[:end], 10)
		if !ok {
			return new(big.Int).Lsh(big.NewInt(1), 200)
		}
		return n
	}
	rapid.Check(t, func(rt *rapid.T) {
		want := rapid.SliceOfNDistinct(name, 0, 8, rapid.ID[string]).Draw(rt, "names")
		files := map[string]string{}
		for _, name := range want {
			files[name] = ""
		}
		slices.SortFunc(want, func(a, b string) int { return cmp.Or(number(a).Cmp(number(b)), cmp.Compare(a, b)) })
		got, err := Files(testutil.WriteFiles(t, files))
		if err != nil {
			rt.Fatal(err)
		}
		if !slices.Equal(got, want) {
			rt.Fatalf("got  %v\nwant %v", got, want)
		}
	})
}
