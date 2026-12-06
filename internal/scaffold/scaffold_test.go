package scaffold

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWriteHTML(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	got, err := Write(Options{Dir: dir, Module: "example.com/shop", TenonVersion: "v0.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		".gitignore", "README.md", "api.go",
		"config/application-dev.yaml", "config/application-prod.yaml", "config/application.yaml",
		"go.mod", "main.go", "main_test.go", "pages.go", "static/app.css",
		"templates/home.html", "templates/layout.html", "zz_tenon_gen.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v", got)
	}
	mod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	for _, s := range []string{"module example.com/shop\n", "require github.com/smxgit/tenon v0.2.0\n", "tool github.com/smxgit/tenon/cmd/tenon\n"} {
		if !strings.Contains(string(mod), s) {
			t.Errorf("go.mod lacks %q:\n%s", s, mod)
		}
	}
	if strings.Contains(string(mod), "replace") {
		t.Errorf("unexpected replace:\n%s", mod)
	}
	layout, _ := os.ReadFile(filepath.Join(dir, "templates/layout.html"))
	if !strings.Contains(string(layout), "<title>shop</title>") || !strings.Contains(string(layout), "{{.Head}}") {
		t.Errorf("layout:\n%s", layout)
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if !strings.HasPrefix(string(ignore), "/shop\n") {
		t.Errorf(".gitignore:\n%s", ignore)
	}

	if _, err := Write(Options{Dir: dir, Module: "example.com/shop", TenonVersion: "v0.2.0"}); err == nil {
		t.Fatal("Write into a non-empty directory: no error")
	}
}

func TestWriteTempl(t *testing.T) {
	dir := t.TempDir()
	got, err := Write(Options{Dir: dir, Module: "shop", TenonVersion: "v0.2.0", Templ: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(got, " "), "views.templ") || strings.Contains(strings.Join(got, " "), "templates/") {
		t.Fatalf("files = %v", got)
	}
	if s := Steps(Options{Templ: true}); s[0][1] != "get" || s[1][2] != "templ" || s[2][1] != "mod" {
		t.Fatalf("steps = %v", s)
	}
}

func TestCheckModule(t *testing.T) {
	for _, m := range []string{"shop", "example.com/shop", "github.com/a-b/c_d.e~f/v2"} {
		if err := checkModule(m); err != nil {
			t.Errorf("checkModule(%q) = %v", m, err)
		}
	}
	for _, m := range []string{"", "/shop", "shop/", "a//b", "../x", "a/./b", ".hidden", "a b", "a;b", "é"} {
		if err := checkModule(m); err == nil {
			t.Errorf("checkModule(%q) accepted", m)
		}
	}
}

// TestGeneratedProjectPasses builds and tests a generated project against
// this repository.
func TestGeneratedProjectPasses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a project")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Dir: t.TempDir(), Module: "example.com/shop", TenonVersion: "v0.0.0", Replace: repo}
	if _, err := Write(o); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Finish(context.Background(), o, &out); err != nil {
		t.Fatalf("Finish: %v\n%s", err, out.String())
	}
	for _, args := range [][]string{{"go", "vet", "./..."}, {"go", "test", "./..."}, {"go", "tool", "tenon", "version"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = o.Dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, b)
		}
	}
}

// TestGeneratedResourcePasses creates an application with a database,
// adds a resource with every field type, mounts it as the printed line
// says, and runs the application's tests, generated ones included.
func TestGeneratedResourcePasses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a project")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	// SQLite always; PostgreSQL and MySQL when their test servers are set
	// (compose.yaml at the root of the repository).
	for _, db := range []string{"sqlite", "pg", "mysql"} {
		t.Run(db, func(t *testing.T) { testResource(t, db) })
	}
}

func testResource(t *testing.T, db string) {
	env := map[string]string{"pg": "TENON_TEST_PG_URL", "mysql": "TENON_TEST_MYSQL_URL"}[db]
	if env != "" && os.Getenv(env) == "" {
		t.Skip(env + " is not set")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Dir: t.TempDir(), Module: "example.com/blog", TenonVersion: "v0.0.0", Replace: repo, DB: db}
	if _, err := Write(o); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Finish(context.Background(), o, &out); err != nil {
		t.Fatalf("Finish: %v\n%s", err, out.String())
	}
	files, err := WriteResource(Resource{Dir: o.Dir, Name: "BlogPost", Fields: []string{
		"title:string", "body:text", "views:int", "rating:float", "published:bool",
		"due:time", "ref:uuid", "subtitle:string:null", "seen_at:time:null", "score:float:null",
	}})
	if err != nil {
		t.Fatalf("WriteResource: %v (wrote %v)", err, files)
	}
	want := []string{
		"blog_post.go", "blog_post_pages.go", "blog_post_test.go",
		"migrations/0001_create_blog_posts.down.sql", "migrations/0001_create_blog_posts.mysql.up.sql",
		"migrations/0001_create_blog_posts.pg.up.sql", "migrations/0001_create_blog_posts.sqlite.up.sql",
		"templates/blog_posts.html",
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v", files)
	}
	main := filepath.Join(o.Dir, "main.go")
	src, _ := os.ReadFile(main)
	mount := "_ = db // tenon gen resource prints the line that mounts a resource on db"
	if !strings.Contains(string(src), mount) || MountLine("BlogPost") != "mountBlogPosts(a, db)" {
		t.Fatalf("main.go:\n%s", src)
	}
	if err := os.WriteFile(main, []byte(strings.Replace(string(src), mount, MountLine("BlogPost"), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteResource(Resource{Dir: o.Dir, Name: "BlogPost", Fields: []string{"title:string"}}); err == nil {
		t.Error("a second BlogPost was written")
	}
	// A resource without time fields still has created_at and updated_at.
	if _, err := WriteResource(Resource{Dir: o.Dir, Name: "Tag", Fields: []string{"label:string"}}); err != nil {
		t.Fatalf("WriteResource Tag: %v", err)
	}
	src, _ = os.ReadFile(main)
	if err := os.WriteFile(main, []byte(strings.Replace(string(src), MountLine("BlogPost"), MountLine("BlogPost")+"\n\t"+MountLine("Tag"), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"go", "vet", "./..."}, {"go", "test", "-count=1", "./..."}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = o.Dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, b)
		}
	}
}

func TestResourceErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		r    Resource
		want string
	}{
		"lower name": {Resource{Name: "post", Fields: []string{"a:string"}}, "Go type name"},
		"no fields":  {Resource{Name: "Post"}, "give the fields"},
		"bad field":  {Resource{Name: "Post", Fields: []string{"Title:string"}}, "lowercase letters"},
		"no type":    {Resource{Name: "Post", Fields: []string{"title"}}, "want name:type"},
		"bad type":   {Resource{Name: "Post", Fields: []string{"title:varchar"}}, `unknown type "varchar"`},
		"id":         {Resource{Name: "Post", Fields: []string{"id:int"}}, "has it already"},
		"twice":      {Resource{Name: "Post", Fields: []string{"a:int", "a:text"}}, "twice"},
		"null bool":  {Resource{Name: "Post", Fields: []string{"ok:bool:null"}}, "two states"},
		"bad table":  {Resource{Name: "Post", Fields: []string{"a:int"}, Table: "Posts"}, "table"},
		"no migrate": {Resource{Name: "Post", Fields: []string{"a:int"}, Dir: t.TempDir()}, "no migrations directory"},
	} {
		if c.r.Dir == "" {
			c.r.Dir = dir
		}
		if _, err := WriteResource(c.r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string][2]string{
		"Post": {"post", "posts"}, "Category": {"category", "categories"}, "Box": {"box", "boxes"},
		"BlogPost": {"blog_post", "blog_posts"}, "Day": {"day", "days"}, "HTTPLog": {"http_log", "http_logs"},
	} {
		if s := snakeOf(in); s != want[0] || plural(s) != want[1] {
			t.Errorf("%s: %s %s", in, s, plural(s))
		}
	}
	for in, want := range map[string]string{"title": "Title", "seen_at": "SeenAt", "user_id": "UserID", "url": "URL"} {
		if got := camel(in); got != want {
			t.Errorf("camel(%q) = %q", in, got)
		}
	}
	if lowerFirst("BlogPosts") != "blogPosts" || lowerFirst("URLList") != "urlList" {
		t.Error(lowerFirst("BlogPosts"), lowerFirst("URLList"))
	}
}
