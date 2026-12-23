package catalog_test

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/josecabralf/dob/internal/catalog"
	"pgregory.net/rapid"
)

// For a longer run, use -rapid.checks and -rapid.steps.
func TestModel(t *testing.T) {
	needPostgres(t)
	pg := openSession(t)
	counts := map[string]*count{}
	var failed []string
	t.Cleanup(func() {
		report(t, counts)
		if failed != nil {
			t.Logf("fewest statements with a failure of this kind:\n%s", pg.shortest(failed))
		}
	})
	rapid.Check(t, func(rt *rapid.T) {
		pg.send("ROLLBACK;\nBEGIN;\n")
		s := &sequence{T: rt, pg: pg, dob: &catalog.Catalog{}, failed: &failed}
		s.readFacts()
		actions := map[string]func(*rapid.T){"": func(*rapid.T) { s.compare(nil) }}
		for name, action := range s.actions() {
			if counts[name] == nil {
				counts[name] = &count{}
			}
			actions[name] = func(*rapid.T) {
				if len(s.tables) == 0 {
					// Most actions need a table, and rapid gives up if it draws too many that cannot run.
					name, action = "create table", s.createTable
				}
				s.count = counts[name]
				action()
			}
		}
		rt.Repeat(actions)
	})
}

type session struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.Writer
	out    *bufio.Reader
	stderr bytes.Buffer
	facts  string
}

const endOfReply = "-- end of reply --"

func openSession(t *testing.T) *session {
	s := &session{t: t, cmd: psqlCommand("postgres")}
	in, err := s.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	s.in, s.out, s.cmd.Stderr = in, bufio.NewReader(out), &s.stderr
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		s.cmd.Wait()
	})
	// Prepared queries take half the time, and the test spends most of its time on them.
	views, queries, _ := strings.Cut(factsQuery+shapeQuery, "\n\nSELECT")
	setup := "\\set ON_ERROR_STOP on\nSET client_min_messages = error;\nSET plan_cache_mode = force_generic_plan;\n" + views
	for i, query := range strings.Split(queries, "\n\nSELECT") {
		setup += fmt.Sprintf("\nPREPARE facts%d AS SELECT %s", i, query)
		s.facts += fmt.Sprintf("EXECUTE facts%d;\n", i)
	}
	s.send(setup + "\\set ON_ERROR_STOP off")
	return s
}

func (s *session) send(input string) string {
	// Without this, a psql that waits for more input would block the test forever.
	timer := time.AfterFunc(30*time.Second, func() { s.cmd.Process.Kill() })
	defer timer.Stop()
	_, err := io.WriteString(s.in, input+"\n\\echo '"+endOfReply+"'\n")
	var reply strings.Builder
	for err == nil {
		var line string
		line, err = s.out.ReadString('\n')
		if strings.TrimSpace(line) == endOfReply {
			return reply.String()
		}
		reply.WriteString(line)
	}
	s.cmd.Wait()
	s.t.Fatalf("psql stopped: %v\ninput: %s\nstderr: %s", err, input, s.stderr.String()[max(0, s.stderr.Len()-1000):])
	return ""
}

type count struct{ accepted, rejected, undone int }

func report(t *testing.T, counts map[string]*count) {
	var total count
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		n := counts[name]
		t.Logf("%-20s %6d accepted %6d rejected %6d undone", name, n.accepted, n.rejected, n.undone)
		total.accepted += n.accepted
		total.rejected += n.rejected
		total.undone += n.undone
	}
	all := total.accepted + total.rejected + total.undone
	t.Logf("%d statements: Postgres accepted %d%%, and %d%% were undone because dob listed them",
		all, 100*(all-total.rejected)/max(all, 1), 100*total.undone/max(all, 1))
	if all > 500 && total.rejected > all/4 {
		t.Errorf("Postgres rejected %d of %d statements, so the test checks too little", total.rejected, all)
	}
}

type sequence struct {
	*rapid.T
	pg       *session
	dob      *catalog.Catalog
	accepted []string
	facts    []string
	model
	count  *count
	failed *[]string
}

const shapeQuery = `

SELECT concat_ws('|', 'partitioned', name, pg_temp.columns(partrelid, partattrs::int2[]))
FROM pg_partitioned_table JOIN tables t ON t.oid = partrelid;

SELECT concat_ws('|', 'partition', child.name, parent.name)
FROM pg_inherits JOIN tables child ON child.oid = inhrelid JOIN tables parent ON parent.oid = inhparent;

SELECT 'schema|' || nspname FROM schemas;

SELECT concat_ws('|', 'partition name', split_part(name, '.', 1), conname)
FROM pg_constraint JOIN tables t ON t.oid = conrelid WHERE relispartition
UNION SELECT concat_ws('|', 'partition name', split_part(name, '.', 1), relname)
FROM pg_index JOIN tables t ON t.oid = indrelid JOIN pg_class i ON i.oid = indexrelid WHERE t.relispartition;
`

func (s *sequence) readFacts() {
	s.facts = factLines(s.pg.send(s.pg.facts))
	s.model = parseFacts(s.facts)
}

func dobFacts(c *catalog.Catalog) []string {
	facts := catalogFacts(c)
	for _, t := range c.Tables {
		name := full(t.QName)
		if t.Partition != nil {
			facts = append(facts, "partitioned|"+name+"|"+strings.Trim(t.Partition.Key.String(), `"`))
		}
		if t.Parent != nil {
			facts = append(facts, "partition|"+name+"|"+full(t.Parent.QName))
		}
	}
	return facts
}

type tolerate func(difference string) bool

func differences(c *catalog.Catalog, facts []string) []string {
	return slices.DeleteFunc(diff(dobFacts(c), facts), func(line string) bool {
		return strings.HasPrefix(line, "> schema|") || strings.HasPrefix(line, "> partition name|")
	})
}

func (s *sequence) compare(tolerated tolerate) {
	lines := differences(s.dob, s.facts)
	if tolerated != nil {
		lines = slices.DeleteFunc(lines, tolerated)
	}
	if len(lines) > 0 {
		s.fail("differences (< dob, > Postgres):\n" + strings.Join(lines, "\n"))
	}
}

func (s *sequence) fail(problem string) {
	*s.failed = slices.Clone(s.accepted)
	s.Fatalf("Postgres accepted:\n%s\n\n%s", strings.Join(s.accepted, "\n"), problem)
}

// rapid removes few statements, because the later choices depend on the earlier ones.
func (pg *session) shortest(statements []string) string {
	kind, problem := pg.replay(statements)
	for i := len(statements) - 1; i >= 0; i-- {
		without := slices.Delete(slices.Clone(statements), i, i+1)
		if otherKind, other := pg.replay(without); otherKind == kind {
			statements, problem = without, other
		}
	}
	return strings.Join(statements, "\n") + "\n\n" + problem
}

func (pg *session) replay(statements []string) (kind, problem string) {
	reply := pg.send("ROLLBACK;\nBEGIN;\n" + strings.Join(statements, "\n") + "\nSELECT 'accepted';")
	if strings.TrimSpace(reply) != "accepted" {
		return "rejected", ""
	}
	c := &catalog.Catalog{}
	err := c.Fold("model", strings.Join(statements, "\n"))
	lines := differences(c, factLines(pg.send(pg.facts)))
	return fmt.Sprint(err != nil, len(c.Unmodelled) > 0, len(lines) > 0),
		fmt.Sprintf("error: %v\nlisted: %v\ndifferences:\n%s", err, c.Unmodelled, strings.Join(lines, "\n"))
}

func (s *sequence) run(stmt string, listable tolerate) {
	stmt += ";"
	reply := s.pg.send("SAVEPOINT step;\n" + stmt + "\n\\echo :SQLSTATE")
	if strings.TrimSpace(reply) != "00000" {
		s.count.rejected++
		s.pg.send("ROLLBACK TO step;")
		return
	}
	before, modelBefore := s.facts, s.model
	s.accepted = append(s.accepted, stmt)
	s.readFacts()
	if err := s.dob.Fold("model", stmt); err != nil {
		s.fail(fmt.Sprintf("dob rejects the last one: %v", err))
	}
	known := s.takesPartitionName()
	if len(s.dob.Unmodelled) == 0 && !known {
		s.count.accepted++
		return
	}
	if !known {
		if listable == nil {
			s.fail(fmt.Sprintf("dob lists the last one: %v", s.dob.Unmodelled))
		}
		s.compare(listable)
	}
	s.count.undone++
	s.pg.send("ROLLBACK TO step;")
	s.facts, s.model = before, modelBefore
	s.accepted = s.accepted[:len(s.accepted)-1]
	s.dob = &catalog.Catalog{}
	if err := s.dob.Fold("model", strings.Join(s.accepted, "\n")); err != nil {
		s.fail(fmt.Sprintf("dob rejects them the second time: %v", err))
	}
}

// Postgres names the constraints and indexes of a partition. dob does not know those names, so it can
// generate the same name for something else.
func (s *sequence) takesPartitionName() bool {
	for _, line := range differences(s.dob, s.facts) {
		f := strings.Split(line, "|")
		schema, owner, _ := strings.Cut(f[1], ".")
		names := []string{owner, f[2]}
		if strings.HasPrefix(line, "< domain|") {
			names = strings.Split(f[5], ",")
		}
		if strings.HasPrefix(line, "< ") && slices.ContainsFunc(names, func(name string) bool {
			return slices.Contains(s.facts, "partition name|"+schema+"|"+name)
		}) {
			return true
		}
	}
	return false
}

func oldNameInExpression(string) bool { return false }

func cascadeToExpression(string) bool { return true }

func ownParts(partition catalog.QName) tolerate {
	return func(difference string) bool {
		return strings.Contains(difference, "|"+full(partition)+"|")
	}
}

func unknownKeys(partition catalog.QName) tolerate {
	return func(difference string) bool {
		return strings.HasPrefix(difference, "> ") && !strings.HasPrefix(difference, "> column|") &&
			ownParts(partition)(difference)
	}
}
