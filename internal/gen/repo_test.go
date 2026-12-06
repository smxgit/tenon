package gen

import (
	"strconv"
	"strings"
	"testing"
)

const repoPrelude = `package a

import (
	"context"
	"time"
	"uuid"

	"github.com/smxgit/tenon/data"
)

var _ time.Time
var _ uuid.UUID

type Note struct {
	ID    uuid.UUID ` + "`db:\",pk\"`" + `
	Owner string
	Title string
	Done  bool
	Color string
	At    time.Time
}
`

func TestRepositoryErrors(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"bad prefix":    {"FetchByOwner(ctx context.Context, o string) ([]Note, error)", "starts with Find, Count, Exists or Delete"},
		"unknown field": {"FindByAuthor(ctx context.Context, a string) ([]Note, error)", `"Author" does not start with a field of Note`},
		"missing param": {"FindByOwnerAndTitle(ctx context.Context, o string) ([]Note, error)", "needs 2 parameters after ctx, it has 1"},
		"wrong type":    {"FindByOwner(ctx context.Context, o int) ([]Note, error)", "parameter o is int, the field Owner is string"},
		"no ctx":        {"FindByOwner(o string) ([]Note, error)", "first parameter is a context.Context"},
		"dangling and":  {"FindByOwnerAnd(ctx context.Context, o string) ([]Note, error)", "a field must follow And or Or"},
		"bad result":    {"FindByOwner(ctx context.Context, o string) (int, error)", "Find methods return"},
		"count result":  {"CountByOwner(ctx context.Context, o string) (int, error)", "Count methods return (int64, error)"},
		"like on bool":  {"FindByDoneContaining(ctx context.Context, d bool) ([]Note, error)", "Containing applies to string fields"},
		"true on str":   {"FindByOwnerTrue(ctx context.Context) ([]Note, error)", "True and False apply to bool fields"},
		"in not slice":  {"FindByOwnerIn(ctx context.Context, o string) ([]Note, error)", "is a slice of string"},
		"page no slice": {"FindByOwner(ctx context.Context, o string, p data.Page) ([]Note, error)", "returns data.Slice[Note]"},
		"slice no page": {"FindByOwner(ctx context.Context, o string) (data.Slice[Note], error)", "needs a data.Page parameter"},
		"order count":   {"CountByOwnerOrderByTitle(ctx context.Context, o string) (int64, error)", "OrderBy goes with Find only"},
		"order field":   {"FindByOwnerOrderByAuthor(ctx context.Context, o string) ([]Note, error)", `OrderBy: "Author"`},
		"query params":  {"//tenon:query SELECT * FROM notes WHERE owner = ?\nByOwner(ctx context.Context) ([]Note, error)", "the query has 1 parameters (?), the method 0"},
		"query result":  {"//tenon:query DELETE FROM notes\nPurge(ctx context.Context) ([]Note, error)", "a statement returns error or (int64, error)"},
		"other dir":     {"//tenon:get /x\nFindByOwner(ctx context.Context, o string) ([]Note, error)", "only //tenon:query"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := moduleDir(t)
			write(t, dir, "a.go", repoPrelude+"\n//tenon:repository notes\ntype Repo interface {\n\tdata.CRUD[Note, uuid.UUID]\n\t"+c.src+"\n}\n")
			_, err := Generate(dir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if !strings.Contains(err.Error(), "a.go:") {
				t.Errorf("error lacks a position: %v", err)
			}
		})
	}
}

func TestRepositoryDeclErrors(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"on struct":   {"//tenon:repository notes\ntype Repo struct{}", "goes on an interface"},
		"no table":    {"//tenon:repository\ntype Repo interface{}", "takes a table"},
		"bad table":   {"//tenon:repository Notes\ntype Repo interface{ data.CRUD[Note, uuid.UUID] }", `table "Notes"`},
		"no entity":   {"//tenon:repository notes\ntype Repo interface{ FindByOwner(ctx context.Context, o string) ([]Note, error) }", "name the entity"},
		"wrong key":   {"//tenon:repository notes\ntype Repo interface{ data.CRUD[Note, string] }", "the key of Note is uuid.UUID, not string"},
		"no pk":       {"type K struct{ A string }\n//tenon:repository ks\ntype Repo interface{ data.CRUD[K, string] }", "needs a primary key"},
		"bad column":  {"type K struct{ A string `db:\"A-b\"` }\n//tenon:repository ks K\ntype Repo interface{}", `column "A-b"`},
		"bad option":  {"type K struct{ A string `db:\",key\"` }\n//tenon:repository ks K\ntype Repo interface{}", `unknown db option "key"`},
		"bad type":    {"type K struct{ A map[string]int }\n//tenon:repository ks K\ntype Repo interface{}", "unsupported column type map[string]int"},
		"uint64":      {"type K struct{ A uint64 }\n//tenon:repository ks K\ntype Repo interface{}", "unsupported column type uint64"},
		"version str": {"type K struct{ A string `db:\",version\"` }\n//tenon:repository ks K\ntype Repo interface{}", "a version field is an integer"},
		"created int": {"type K struct{ A int `db:\",created\"` }\n//tenon:repository ks K\ntype Repo interface{}", "created and updated fields are time.Time"},
		"own New":     {"//tenon:repository notes\ntype Repo interface{ data.CRUD[Note, uuid.UUID] }\nfunc NewRepo() {}", "NewRepo is written by tenon generate"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := moduleDir(t)
			write(t, dir, "a.go", repoPrelude+"\n"+c.src+"\n")
			_, err := Generate(dir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestParseDerived(t *testing.T) {
	e := &entity{name: "Note"}
	for _, f := range []string{"ID", "Owner", "OwnerName", "Color", "Order", "Done"} {
		e.cols = append(e.cols, &column{field: f, name: snake(f)})
	}
	for name, want := range map[string]string{
		"FindByOwner":                      "Find 0 [Owner Equals] []",
		"FindByOwnerName":                  "Find 0 [OwnerName Equals] []",
		"FindByColorOrOwnerNot":            "Find 0 [Color Equals OR Owner Not] []",
		"FindFirstByOrderOrderByColorDesc": "Find 1 [Order Equals] [color DESC]",
		"FindTop3ByDoneFalseOrderByID":     "Find 3 [Done False] [id]",
		"FindAllByOrderByOwnerAscColor":    "Find 0 [] [owner color]",
		"FindAll":                          "Find 0 [] []",
		"CountByOwnerContainingIgnoreCase": "Count 0 [Owner Containing ic] []",
		"ExistsByColor":                    "Exists 0 [Color Equals] []",
		"DeleteByOwnerIn":                  "Delete 0 [Owner In] []",
	} {
		q, err := parseDerived(name, e)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var preds []string
		for _, p := range q.preds {
			s := p.col.field + " " + p.op
			if p.or {
				s = "OR " + s
			}
			if p.ignoreCase {
				s += " ic"
			}
			preds = append(preds, s)
		}
		got := q.action + " " + strconv.Itoa(q.limit) + " [" + strings.Join(preds, " ") + "] [" + strings.Join(q.order, " ") + "]"
		if got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	for _, bad := range []string{"FindBy", "FindTopByOwner", "FindByOwnerOr", "FindByOwnerOrderBy", "FindByOwnerXyz"} {
		if _, err := parseDerived(bad, e); err == nil {
			t.Errorf("%s parsed", bad)
		}
	}
}

func TestSnake(t *testing.T) {
	for in, want := range map[string]string{"ID": "id", "UserID": "user_id", "CreatedAt": "created_at", "HTTPServer": "http_server", "A1B": "a1_b", "Title": "title"} {
		if got := snake(in); got != want {
			t.Errorf("snake(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	for q, want := range map[string]int{
		"SELECT * FROM t WHERE a = ? AND b = ?": 2,
		"SELECT '?' FROM t WHERE a = ?":         1,
		"SELECT a -- ?\nFROM t WHERE a = ?":     1,
		"SELECT /* ? */ a FROM t WHERE b ?? ?":  1,
	} {
		if got := placeholders(q); got != want {
			t.Errorf("placeholders(%q) = %d, want %d", q, got, want)
		}
	}
}

// TestRepositoryExistsInline: Exists methods pass their constant query to
// QueryRow themselves, so that tenon audit's sql-concat rule finds no
// query passed through a helper.
func TestRepositoryExistsInline(t *testing.T) {
	dir := moduleDir(t)
	write(t, dir, "a.go", repoPrelude+"\n//tenon:repository notes\ntype Repo interface {\n\tdata.CRUD[Note, uuid.UUID]\n\tExistsByOwner(ctx context.Context, o string) (bool, error)\n}\n")
	b, err := Generate(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "tenonExists") {
		t.Error("a helper receives the query")
	}
	for _, want := range []string{`r.db.QueryRow(ctx, "SELECT 1 FROM notes WHERE id = ?", id).Scan(&one)`, `r.db.QueryRow(ctx, "SELECT 1 FROM notes WHERE owner = ? LIMIT 1", o).Scan(&one)`, "errors.Is(err, data.ErrNotFound)"} {
		if !strings.Contains(s, want) {
			t.Errorf("generated code lacks %s", want)
		}
	}
}
