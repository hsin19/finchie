package db_test

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

// The deployment's Database Observability (Grafana Alloy) explains the queries pg_stat_statements lists,
// from the text pg_stat_statements keeps of them: every constant turned into a parameter $n of its own,
// and in a query with a list of constants (IN ('a', 'b'), ARRAY[...]) every use of a parameter as well.
// It PREPAREs that text and EXPLAINs its generic plan with every parameter NULL. A constant that only its literal gave a type (a key of jsonb_build_object, a day added to a date)
// leaves its parameter untyped and the query unplannable, an error in Postgres's log each time the query
// runs. This does the same to every query sqlc generated, with the text pg_stat_statements itself makes of
// it, and says what to cast (unplannable).
//
// Alloy leaves out a query with a word of its deny list (ExplainReservedWordDenyList), the writes
// among them, and so does this: an ON CONFLICT clause infers its index from the constants of the index's
// predicate, which no cast keeps a parameter from hiding.
func TestEveryQueryPlansWithItsConstantsTurnedIntoParameters(t *testing.T) {
	queries := sqlcQueries(t)
	pool := testdb.Pool(t)
	ctx := t.Context()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	pg := conn.Conn().PgConn()
	// Planned is enough for a query to be listed, so one whose run fails below is listed all the same.
	// BEGIN and ROLLBACK are left out of the list.
	if err := pg.Exec(ctx, `
		CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
		SET pg_stat_statements.track_planning = on;
		SET pg_stat_statements.track_utility = off;
		SET plan_cache_mode = force_generic_plan`).Close(); err != nil {
		t.Fatal(err)
	}
	sources := map[string][]string{}

	for _, q := range queries {
		if writes(q.sql) {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			text := keptText(t, conn, q.sql)
			// Lined up for every query, not only a failing one, so a failure always names its constant.
			pieces, err := lineUp(q.sql, text)
			if err != nil {
				t.Fatalf("%s: %s: cannot line up what pg_stat_statements keeps with the query: %v\nkept:\n%s", q.file, q.name, err, text)
			}
			planErr := plan(ctx, pg, text)
			if planErr == nil {
				return
			}
			if sources[q.file] == nil {
				content, err := os.ReadFile(q.file)
				if err != nil {
					t.Fatal(err)
				}
				sources[q.file] = strings.Split(string(content), "\n")
			}
			lines := sources[q.file]

			// Each constant, and each use of a parameter that appears more than once, as a parameter alone:
			// the ones Postgres cannot plan are the ones to cast.
			fresh := fmt.Sprintf("$%d", highestParam(q.sql)+1)
			uses := map[string]int{}
			for _, p := range pieces {
				if p.param {
					uses[q.sql[p.start:p.end]]++
				}
			}
			blamed := false
			for _, p := range pieces {
				literal := q.sql[p.start:p.end]
				if p.param && uses[literal] == 1 {
					continue
				}
				err := plan(ctx, pg, q.sql[:p.start]+fresh+q.sql[p.end:])
				if err == nil {
					continue
				}
				blamed = true
				at := fmt.Sprintf("%s:%d: %s", q.file, sourceLine(lines, q, p), q.name)
				if p.param {
					t.Errorf("%s: parameter %s here takes its type from another of its uses: %v\n%s In a query with a list of constants (IN ('a', 'b'), ARRAY[...]), pg_stat_statements makes each use of a parameter a parameter of its own: cast this use as well, as the others are (for example @accounts::bigint[] each time).", at, literal, err, unplannable)
				} else {
					t.Errorf("%s: the literal %s, as an untyped parameter, leaves the query unplannable: %v\n%s Give the literal a :: cast: a key of jsonb_build_object is 'id'::text; a day after a date is + '1 day'::interval, not + 1; and write '1 day'::interval, not interval '1 day', which becomes interval $1 and does not parse. A literal its context fixes (= 1, ON true, round(x, 2)) needs none.", at, literal, err, unplannable)
				}
			}
			if !blamed {
				t.Errorf("%s:%d: %s: unplannable with its constants as parameters, though none of them alone is: %v\n%s Cast the literals.\nkept:\n%s",
					q.file, sourceLine(lines, q, piece{}), q.name, planErr, unplannable, text)
			}
		})
	}
}

// Why a failure matters, for its message.
const unplannable = "The deployment's Database Observability (Grafana Alloy) PREPAREs every query it explains with its constants turned into untyped parameters, as pg_stat_statements keeps the query, and one Postgres cannot type leaves the query unplannable, with an error in Postgres's log each time the query runs."

type sqlcQuery struct {
	file string // its .sql under queries/
	name string
	sql  string // as sqlc generated it, and as the backend sends it
}

// sqlcQueries reads the queries out of the code sqlc generated, where they carry the $n parameters the
// backend sends; `-- name:` and the file name lead back to the .sql they came from.
func sqlcQueries(t *testing.T) []sqlcQuery {
	t.Helper()
	paths, err := filepath.Glob("dbq/*.sql.go")
	if err != nil {
		t.Fatal(err)
	}
	var queries []sqlcQuery
	fset := token.NewFileSet()
	for _, path := range paths {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				for _, value := range spec.(*ast.ValueSpec).Values {
					lit, ok := value.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					sql, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					header, _, _ := strings.Cut(sql, "\n")
					fields := strings.Fields(header)
					if len(fields) < 3 || fields[0] != "--" || fields[1] != "name:" {
						continue
					}
					queries = append(queries, sqlcQuery{
						file: filepath.Join("queries", strings.TrimSuffix(filepath.Base(path), ".go")),
						name: fields[2],
						sql:  sql,
					})
				}
			}
		}
	}
	if len(queries) == 0 {
		t.Fatal("no queries in dbq/")
	}
	return queries
}

// keptText returns the text pg_stat_statements keeps of a query, after running it once with every
// parameter NULL and rolling it back.
func keptText(t *testing.T, conn *pgxpool.Conn, sql string) string {
	t.Helper()
	ctx := t.Context()
	pg := conn.Conn().PgConn()
	if err := pg.Exec(ctx, "SELECT pg_stat_statements_reset(); BEGIN").Close(); err != nil {
		t.Fatal(err)
	}
	statement, err := pg.Prepare(ctx, "", sql, nil)
	if err != nil {
		t.Fatalf("prepare the query as sqlc wrote it: %v", err)
	}
	// A NOT NULL column may refuse the NULLs; the query was planned, and listed, by then.
	_, _ = pg.ExecPrepared(ctx, "", make([][]byte, len(statement.ParamOIDs)), nil, nil).Close()
	if err := pg.Exec(ctx, "ROLLBACK").Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Conn().Query(ctx, "SELECT query FROM pg_stat_statements WHERE query NOT LIKE '%pg_stat_statements%'")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 {
		t.Fatalf("pg_stat_statements lists %q, want the query alone", kept)
	}
	return kept[0]
}

var (
	// Comments, strings, and quoted names, which hold no keyword.
	notKeywordsPattern = regexp.MustCompile(`--[^\n]*|/\*[\s\S]*?\*/|'(?:[^']|'')*'|"(?:[^"]|"")*"`)
	wordPattern        = regexp.MustCompile(`[A-Za-z_][A-Za-z_0-9]*`)
)

// writes tells the queries Alloy will not explain for the writes they make, as Alloy tells them: by a
// word of the query, UPDATE not counting after FOR (FOR UPDATE, FOR NO KEY UPDATE).
func writes(sql string) bool {
	words := wordPattern.FindAllString(notKeywordsPattern.ReplaceAllString(sql, " "), -1)
	for i, word := range words {
		switch strings.ToUpper(word) {
		case "INSERT", "DELETE", "MERGE":
			return true
		case "UPDATE":
			if !slices.ContainsFunc(words[max(0, i-3):i], func(w string) bool { return strings.EqualFold(w, "FOR") }) {
				return true
			}
		}
	}
	return false
}

var paramPattern = regexp.MustCompile(`\$\d+`)

// highestParam is how many NULLs Alloy passes to EXECUTE, found as Alloy finds it.
func highestParam(sql string) int {
	highest := 0
	for _, p := range paramPattern.FindAllString(sql, -1) {
		if n, _ := strconv.Atoi(p[1:]); n > highest {
			highest = n
		}
	}
	return highest
}

// plan does what Alloy does with the text it reads from pg_stat_statements.
func plan(ctx context.Context, pg *pgconn.PgConn, text string) (err error) {
	if err := pg.Exec(ctx, "PREPARE alloy AS "+text).Close(); err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	defer func() {
		if deallocErr := pg.Exec(ctx, "DEALLOCATE alloy").Close(); deallocErr != nil && err == nil {
			err = fmt.Errorf("deallocate: %w", deallocErr)
		}
	}()
	execute := "EXPLAIN (FORMAT JSON) EXECUTE alloy"
	if n := highestParam(text); n > 0 {
		execute += "(" + strings.TrimSuffix(strings.Repeat("NULL,", n), ",") + ")"
	}
	if err := pg.Exec(ctx, execute).Close(); err != nil {
		return fmt.Errorf("explain: %w", err)
	}
	return nil
}

// A constant, or a use of a parameter, in the query as sqlc wrote it, which pg_stat_statements made a
// parameter of its own.
type piece struct {
	start, end int
	param      bool
}

// A parameter in the kept text; a list of constants squashed into one carries a comment after it.
var keptParamPattern = regexp.MustCompile(`\$\d+( /\*, \.\.\. \*/)?`)

// lineUp finds what each parameter of the kept text stands for in the query as sqlc wrote it. The two
// are the same text but for those, and the comments before the statement, which pg_stat_statements drops.
func lineUp(written, kept string) ([]piece, error) {
	marks := keptParamPattern.FindAllStringIndex(kept, -1)
	if len(marks) == 0 {
		return nil, nil
	}
	head := kept[:marks[0][0]]
	at := strings.Index(written, head)
	if at < 0 {
		return nil, fmt.Errorf("the query has no %q", head)
	}
	at += len(head)
	pieces := make([]piece, 0, len(marks))
	for i, mark := range marks {
		next := kept[mark[1]:]
		if i+1 < len(marks) {
			next = kept[mark[1]:marks[i+1][0]]
		}
		squashed := strings.HasSuffix(kept[mark[0]:mark[1]], "*/")
		param := paramPattern.FindStringIndex(written[at:])
		var end int
		switch {
		case squashed:
			n := strings.Index(written[at:], next)
			if n <= 0 {
				return nil, fmt.Errorf("no list of constants before %.40q", next)
			}
			end = at + n
		case param != nil && param[0] == 0:
			end = at + param[1]
		default:
			end = constantEnd(written, at)
		}
		if !strings.HasPrefix(written[end:], next) {
			return nil, fmt.Errorf("after %q the query goes on %.40q, not %.40q", written[at:end], written[end:], next)
		}
		pieces = append(pieces, piece{start: at, end: end, param: !squashed && param != nil && param[0] == 0})
		at = end + len(next)
	}
	return pieces, nil
}

// constantEnd returns where the constant that starts at s[i] ends, measured as pg_stat_statements
// measures it: one token of Postgres's lexer, with a minus sign before a number.
func constantEnd(s string, i int) int {
	j := i
	if s[j] == '-' {
		j++
		for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n') {
			j++
		}
	}
	escapes := false
	switch {
	case strings.HasPrefix(strings.ToUpper(s[j:]), "U&'"):
		j += 2
	case j+1 < len(s) && s[j+1] == '\'' && strings.IndexByte("EeBbXxNn", s[j]) >= 0:
		escapes = s[j] == 'E' || s[j] == 'e'
		j++
	}
	switch c := s[j]; {
	case c == '\'':
		for j++; j < len(s); j++ {
			switch {
			case escapes && s[j] == '\\':
				j++
			case s[j] == '\'' && j+1 < len(s) && s[j+1] == '\'':
				j++
			case s[j] == '\'':
				return j + 1
			}
		}
		return len(s)
	case c == '$':
		tag := s[j : j+strings.IndexByte(s[j+1:], '$')+2]
		return j + len(tag) + strings.Index(s[j+len(tag):], tag) + len(tag)
	case c >= '0' && c <= '9' || c == '.':
		for j++; j < len(s); j++ {
			exponentSign := (s[j] == '+' || s[j] == '-') && (s[j-1] == 'e' || s[j-1] == 'E')
			if !isWordByte(s[j]) && s[j] != '.' && !exponentSign {
				break
			}
		}
		return j
	default: // true, false, NULL
		for j < len(s) && isWordByte(s[j]) {
			j++
		}
		return j
	}
}

// A parameter as the .sql names it (@name, sqlc.arg(name)) or as sqlc generates it ($n).
var anyParamPattern = regexp.MustCompile(`@\w+|sqlc\.n?arg\([^)]*\)|\$\d+`)

// sameLine makes a line of the .sql and the line sqlc generated of it read the same.
func sameLine(line string) string {
	return anyParamPattern.ReplaceAllString(strings.TrimSpace(line), "$$")
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// sourceLine returns the line of the .sql file a piece of the query is on: the line that reads as the
// generated one does, or else the first that holds the piece, of the query's own lines. sqlc leaves
// comments out of what it generates, so the lines are not counted. The zero piece gives the query's name.
func sourceLine(lines []string, q sqlcQuery, p piece) int {
	first, last := -1, len(lines)
	for i, line := range lines {
		fields := strings.Fields(line)
		named := len(fields) >= 3 && fields[0] == "--" && fields[1] == "name:"
		switch {
		case named && fields[2] == q.name:
			first = i
		case named && first >= 0:
			last = i
		}
		if last < len(lines) {
			break
		}
	}
	if first < 0 || p.end == 0 {
		return first + 1
	}
	lineStart := strings.LastIndexByte(q.sql[:p.start], '\n') + 1
	lineEnd := strings.IndexByte(q.sql[p.start:], '\n')
	if lineEnd < 0 {
		lineEnd = len(q.sql) - p.start
	}
	generated := sameLine(q.sql[lineStart : p.start+lineEnd])
	for i := first; i < last; i++ {
		if sameLine(lines[i]) == generated {
			return i + 1
		}
	}
	for i := first; i < last; i++ {
		if strings.Contains(lines[i], q.sql[p.start:p.end]) {
			return i + 1
		}
	}
	return first + 1
}
