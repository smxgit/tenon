package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// setup describes a test configuration. Nothing comes from the real process.
type setup struct {
	files    map[string]string
	env      []string
	args     []string
	profiles []string
	dotenv   DotEnvMode
	secrets  []string
	extra    []Source
}

func load(t *testing.T, s setup) *Config {
	t.Helper()
	c, err := tryLoad(s)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}

func tryLoad(s setup) (*Config, error) {
	fsys := fstest.MapFS{}
	for name, data := range s.files {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	env := s.env
	if env == nil {
		env = []string{}
	}
	args := s.args
	if args == nil {
		args = []string{}
	}
	secrets := s.secrets
	if secrets == nil {
		secrets = []string{}
	}
	return Load(context.Background(), Options{
		Profiles: s.profiles, FS: fsys, Env: env, Args: args,
		DotEnv: s.dotenv, SecretDirs: secrets, Extra: s.extra,
	})
}

func bindOK[T any](t *testing.T, c *Config, prefix string) T {
	t.Helper()
	v, err := BindErr[T](c, prefix)
	if err != nil {
		t.Fatalf("Bind(%q): %v", prefix, err)
	}
	return v
}

func wantErr(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want one containing %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Fatalf("error = %q, want it to contain %q", err, p)
		}
	}
}

type staticSource struct {
	name    string
	entries []Entry
}

func (s staticSource) Name() string                          { return s.name }
func (s staticSource) Load(context.Context) ([]Entry, error) { return s.entries, nil }

func TestPrecedence(t *testing.T) {
	secretDir := t.TempDir()
	writeFile(t, filepath.Join(secretDir, "app.value"), "secret-file\n")

	type App struct {
		Value string `default:"default"`
	}
	full := setup{
		profiles: []string{"dev"},
		files: map[string]string{
			"application.yaml":     "app:\n  value: yaml",
			"application.json":     `{"app": {"value": "json"}}`,
			"application-dev.yaml": "app:\n  value: profile",
			".env":                 "TENON_APP_VALUE=dotenv",
			".env.dev":             "TENON_APP_VALUE=dotenv-dev",
		},
		env:     []string{"TENON_APP_VALUE=env"},
		secrets: []string{secretDir},
		extra:   []Source{staticSource{"vault", []Entry{{Key: "app.value", Value: "extra"}}}},
		args:    []string{"--app.value=flag"},
	}
	steps := []struct {
		want   string
		origin string
		remove func(s *setup)
	}{
		{"flag", "flag --app.value", func(s *setup) { s.args = nil }},
		{"extra", "vault", func(s *setup) { s.extra = nil }},
		{"secret-file", "file " + secretDir, func(s *setup) { s.secrets = nil }},
		{"env", "env TENON_APP_VALUE", func(s *setup) { s.env = nil }},
		{"dotenv-dev", ".env.dev:1", func(s *setup) { delete(s.files, ".env.dev") }},
		{"dotenv", ".env:1", func(s *setup) { delete(s.files, ".env") }},
		{"profile", "application-dev.yaml:2:10", func(s *setup) { delete(s.files, "application-dev.yaml") }},
		{"json", "application.json:1:19", func(s *setup) { delete(s.files, "application.json") }},
		{"yaml", "application.yaml:2:10", func(s *setup) { delete(s.files, "application.yaml") }},
		{"default", "", nil},
	}
	s := full
	s.files = map[string]string{}
	for k, v := range full.files {
		s.files[k] = v
	}
	for _, step := range steps {
		c := load(t, s)
		got := bindOK[App](t, c, "app")
		if got.Value != step.want {
			t.Fatalf("value = %q, want %q", got.Value, step.want)
		}
		if step.origin != "" {
			entries := c.Entries()
			if len(entries) != 1 || !strings.HasPrefix(entries[0].Origin, step.origin) {
				t.Fatalf("entries = %+v, want origin %q", entries, step.origin)
			}
		}
		if step.remove != nil {
			step.remove(&s)
		}
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestProfiles(t *testing.T) {
	c := load(t, setup{
		env: []string{"TENON_PROFILE= dev, local ,"},
		files: map[string]string{
			"application.yaml":       "a: base\nb: base\nc: base",
			"application-dev.yaml":   "a: dev\nb: dev",
			"application-local.yaml": "a: local",
		},
	})
	if got := c.Profiles(); !reflect.DeepEqual(got, []string{"dev", "local"}) {
		t.Fatalf("Profiles = %q", got)
	}
	if !c.Active("local") || c.Active("prod") {
		t.Fatal("Active is wrong")
	}
	type T struct{ A, B, C string }
	if got := bindOK[T](t, c, ""); got != (T{"local", "dev", "base"}) {
		t.Fatalf("Bind = %+v", got)
	}

	for _, bad := range []string{"../x", "a b", "dev,dev"} {
		if _, err := tryLoad(setup{env: []string{"TENON_PROFILE=" + bad}}); err == nil {
			t.Errorf("profile %q accepted", bad)
		}
	}
}

func TestDotEnvMode(t *testing.T) {
	files := map[string]string{".env": "TENON_A=1\nOTHER=x"}
	type T struct{ A string }
	tests := []struct {
		name     string
		mode     DotEnvMode
		profiles []string
		want     string
	}{
		{"dev profile", DotEnvDev, []string{"dev"}, "1"},
		{"no dev profile", DotEnvDev, []string{"prod"}, ""},
		{"always", DotEnvAlways, nil, "1"},
		{"never", DotEnvNever, []string{"dev"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := load(t, setup{files: files, dotenv: tt.mode, profiles: tt.profiles})
			if got := bindOK[T](t, c, ""); got.A != tt.want {
				t.Fatalf("A = %q, want %q", got.A, tt.want)
			}
		})
	}
}

type Level int

func (l *Level) UnmarshalText(b []byte) error {
	switch string(b) {
	case "debug":
		*l = -4
	case "info":
		*l = 0
	default:
		return fmt.Errorf("unknown level %q", b)
	}
	return nil
}

type Embedded struct {
	Region string
}

type Everything struct {
	Embedded
	Name     string
	Enabled  bool
	Port     uint16
	Ratio    float64
	Delta    int8
	Timeout  time.Duration
	Level    Level
	Addr     netip.Addr
	Password Secret[string]
	Token    Secret[[]byte]
	Hosts    []string
	Ports    []int
	Servers  []Server
	Labels   map[string]string
	Nested   *Server
	Absent   *Server
	Raw      []byte
	Renamed  string `cfg:"other-name"`
	Dotted   string `cfg:"deep.inside"`
	Skipped  string `cfg:"-"`
	hidden   string
	HTTPPort int
}

type Server struct {
	Host string
	Port int `default:"80"`
}

func TestBindTypes(t *testing.T) {
	yaml := `
region: eu
name: app
enabled: true
port: 8080
ratio: 0.5
delta: -3
timeout: 1m30s
level: debug
addr: 192.0.2.1
password: s3cret
token: abc
hosts: [a, b]
ports: 80, 443
servers:
  - host: x
  - host: y
    port: 8443
labels:
  App-Name: tenon
  tier: web
nested:
  host: n
raw: bytes
other-name: renamed
deep:
  inside: dotted
http_port: 9000
`
	c := load(t, setup{files: map[string]string{"application.yaml": yaml}})
	got := bindOK[Everything](t, c, "")
	want := Everything{
		Embedded: Embedded{Region: "eu"},
		Name:     "app", Enabled: true, Port: 8080, Ratio: 0.5, Delta: -3,
		Timeout: 90 * time.Second, Level: -4, Addr: netip.MustParseAddr("192.0.2.1"),
		Password: NewSecret("s3cret"), Token: NewSecret([]byte("abc")),
		Hosts: []string{"a", "b"}, Ports: []int{80, 443},
		Servers: []Server{{"x", 80}, {"y", 8443}},
		Labels:  map[string]string{"App-Name": "tenon", "tier": "web"},
		Nested:  &Server{"n", 80},
		Raw:     []byte("bytes"), Renamed: "renamed", Dotted: "dotted", HTTPPort: 9000,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Bind:\n got  %#v\n want %#v", got, want)
	}
	if err := c.CheckUnused(); err != nil {
		t.Fatalf("CheckUnused: %v", err)
	}
}

func TestBindRootStringWithoutPrefix(t *testing.T) {
	c := load(t, setup{files: map[string]string{"application.yaml": "greeting: hi"}})
	if got := bindOK[string](t, c, "greeting"); got != "hi" {
		t.Fatalf("Bind[string] = %q", got)
	}
}

func TestBindErrors(t *testing.T) {
	type Required struct {
		URL  string `validate:"required"`
		Name string `validate:"required"`
	}
	tests := []struct {
		name  string
		yaml  string
		bind  func(c *Config) error
		parts []string
	}{
		{"wrong int", "port: ten", func(c *Config) error { _, err := BindErr[struct{ Port int }](c, ""); return err },
			[]string{"application.yaml:1:7", "port", `"ten" is not a valid int`}},
		{"overflow", "port: 70000", func(c *Config) error { _, err := BindErr[struct{ Port uint16 }](c, ""); return err },
			[]string{`"70000" is not a valid uint16`}},
		{"bool", "on: yes", func(c *Config) error { _, err := BindErr[struct{ On bool }](c, ""); return err },
			[]string{"bool (true or false)"}},
		{"duration", "t: 10", func(c *Config) error { _, err := BindErr[struct{ T time.Duration }](c, ""); return err },
			[]string{"duration"}},
		{"secret masked", "p: abc", func(c *Config) error { _, err := BindErr[struct{ P Secret[int] }](c, ""); return err },
			[]string{"****** is not a valid"}},
		{"required missing", "url: x", func(c *Config) error { _, err := BindErr[Required](c, ""); return err },
			[]string{"config: name: is required"}},
		{"required empty", "url:\nname: n", func(c *Config) error { _, err := BindErr[Required](c, ""); return err },
			[]string{"application.yaml:1:5: url: is required but empty"}},
		{"scalar for struct", "s: x", func(c *Config) error { _, err := BindErr[struct{ S Server }](c, ""); return err },
			[]string{"s: expected a mapping"}},
		{"struct for scalar", "s:\n  a: 1", func(c *Config) error { _, err := BindErr[struct{ S string }](c, ""); return err },
			[]string{"expected a single value, found a below it"}},
		{"list for scalar", "s: [1]", func(c *Config) error { _, err := BindErr[struct{ S string }](c, ""); return err },
			[]string{"found a list"}},
		{"bad list item", "s: 1, x", func(c *Config) error { _, err := BindErr[struct{ S []int }](c, ""); return err },
			[]string{`item "x" is not a valid int`}},
		{"bad list index", "s:\n  a: 1", func(c *Config) error { _, err := BindErr[struct{ S []int }](c, ""); return err },
			[]string{`expected a list index, found "a"`}},
		{"bad validate rule", "", func(c *Config) error {
			_, err := BindErr[struct {
				S string `validate:"email"`
			}](c, "")
			return err
		}, []string{`unsupported validate rule "email"`}},
		{"bad default", "", func(c *Config) error {
			_, err := BindErr[struct {
				N int `default:"x"`
			}](c, "")
			return err
		}, []string{"default: n: invalid default"}},
		{"unsupported type", "f: x", func(c *Config) error { _, err := BindErr[struct{ F func() }](c, ""); return err },
			[]string{"unsupported type func()"}},
		{"interpolation", "a: ${MISSING}", func(c *Config) error { _, err := BindErr[struct{ A string }](c, ""); return err },
			[]string{"undefined reference ${MISSING}"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := load(t, setup{files: map[string]string{"application.yaml": tt.yaml}})
			wantErr(t, tt.bind(c), tt.parts...)
		})
	}
}

func TestBindRecordsErrors(t *testing.T) {
	c := load(t, setup{files: map[string]string{"application.yaml": "port: x"}})
	_ = Bind[struct{ Port int }](c, "")
	wantErr(t, c.Err(), "port")
}

func TestListReplacement(t *testing.T) {
	c := load(t, setup{
		profiles: []string{"prod"},
		files: map[string]string{
			"application.yaml":      "hosts: [a, b, c]\nports: [1, 2]",
			"application-prod.yaml": "hosts: [x]",
		},
	})
	type T struct {
		Hosts []string
		Ports []int
	}
	got := bindOK[T](t, c, "")
	if !reflect.DeepEqual(got, T{Hosts: []string{"x"}, Ports: []int{1, 2}}) {
		t.Fatalf("Bind = %+v", got)
	}
}

func TestEnvMatching(t *testing.T) {
	type DS struct {
		URL      Secret[string]
		MaxConns int `cfg:"max-conns"`
		Replicas []struct{ Host string }
		Hosts    []string
		Labels   map[string]string
		Pool     *struct{ MinIdle int }
	}
	c := load(t, setup{
		files: map[string]string{"application.yaml": "datasource:\n  max-conns: 5\n  hosts: [a]"},
		env: []string{
			"TENON_DATASOURCE_URL=postgres://x",
			"TENON_DATASOURCE_MAX_CONNS=20",
			"TENON_DATASOURCE_REPLICAS_0_HOST=r0",
			"TENON_DATASOURCE_REPLICAS_1_HOST=r1",
			"TENON_DATASOURCE_HOSTS=h1, h2",
			"TENON_DATASOURCE_LABELS_TEAM=core",
			"TENON_DATASOURCE_POOL_MIN_IDLE=2",
			"TENON_PROFILE=",
			"HOME=/home/x",
		},
	})
	got := bindOK[DS](t, c, "datasource")
	if got.URL.Value() != "postgres://x" || got.MaxConns != 20 ||
		len(got.Replicas) != 2 || got.Replicas[1].Host != "r1" ||
		!reflect.DeepEqual(got.Hosts, []string{"h1", "h2"}) ||
		got.Labels["team"] != "core" || got.Pool == nil || got.Pool.MinIdle != 2 {
		t.Fatalf("Bind = %+v", got)
	}
	if err := c.CheckUnused(); err != nil {
		t.Fatalf("CheckUnused: %v", err)
	}
	for _, e := range c.Entries() {
		if e.Key == "datasource.url" && (e.Value != "******" || !e.Secret) {
			t.Fatalf("secret entry not masked: %+v", e)
		}
	}
}

func TestEnvAmbiguous(t *testing.T) {
	type T struct {
		AB string `cfg:"a-b"`
		A  struct{ B string }
	}
	c := load(t, setup{env: []string{"TENON_X_A_B=1"}})
	_, err := BindErr[T](c, "x")
	wantErr(t, err, "env TENON_X_A_B: ambiguous", "x.a-b", "x.a.b")
}

func TestCheckUnused(t *testing.T) {
	secretDir := t.TempDir()
	writeFile(t, filepath.Join(secretDir, "postgres-password"), "x")
	writeFile(t, filepath.Join(secretDir, "other.key"), "y")
	c := load(t, setup{
		files:   map[string]string{"application.yaml": "server:\n  port: 1\n  prot: 2\nlog: x"},
		env:     []string{"TENON_SERVER_HOST=h", "TENON_PROFILE=", "PATH=/bin"},
		args:    []string{"--log=y", "--verbose", "positional", "--", "--after=z"},
		secrets: []string{secretDir},
	})
	_ = bindOK[struct{ Port int }](t, c, "server")
	err := c.CheckUnused()
	wantErr(t, err, "application.yaml:3:9: unknown key server.prot", "flag --log: unknown key log",
		"env TENON_SERVER_HOST: no configuration key matches")
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "after") {
		t.Fatalf("CheckUnused reported a secret file or an argument after --: %v", err)
	}
}

func TestServiceLinksIgnored(t *testing.T) {
	// Kubernetes injects these for a Service named tenon-crud.
	links := []string{
		"TENON_CRUD_SERVICE_HOST=10.0.0.1",
		"TENON_CRUD_SERVICE_PORT=80",
		"TENON_CRUD_SERVICE_PORT_HTTP=80",
		"TENON_CRUD_PORT=tcp://10.0.0.1:80",
		"TENON_CRUD_PORT_80_TCP=tcp://10.0.0.1:80",
		"TENON_CRUD_PORT_80_TCP_ADDR=10.0.0.1",
		"TENON_CRUD_PORT_80_TCP_PORT=80",
		"TENON_CRUD_PORT_80_TCP_PROTO=tcp",
	}
	type Crud struct {
		Port int
	}
	c := load(t, setup{env: append(links, "TENON_CRUD_MODE=x", "TENON_SERVR_PORT=1")})
	got := bindOK[Crud](t, c, "crud")
	if got.Port != 0 {
		t.Fatalf("service link bound as configuration: %+v", got)
	}
	err := c.CheckUnused()
	wantErr(t, err, "TENON_CRUD_MODE", "TENON_SERVR_PORT")
	if strings.Contains(err.Error(), "SERVICE") || strings.Contains(err.Error(), "_TCP") {
		t.Fatalf("service links reported: %v", err)
	}
	// Still visible to interpolation.
	if v, ok := c.Lookup("missing"); ok {
		t.Fatalf("Lookup(missing) = %q", v)
	}
	c = load(t, setup{
		files: map[string]string{"application.yaml": "url: http://${TENON_CRUD_SERVICE_HOST}"},
		env:   links,
	})
	if v, _ := c.Lookup("url"); v != "http://10.0.0.1" {
		t.Fatalf("interpolated url = %q", v)
	}
}

func TestLookup(t *testing.T) {
	c := load(t, setup{
		files: map[string]string{"application.yaml": "server:\n  port: 1\nname: ${HOME}/x"},
		env:   []string{"TENON_SERVER_PORT=2", "HOME=/home/u"},
	})
	if v, ok := c.Lookup("server.port"); !ok || v != "2" {
		t.Fatalf("Lookup(server.port) = %q, %v", v, ok)
	}
	if v, ok := c.Lookup("name"); !ok || v != "/home/u/x" {
		t.Fatalf("Lookup(name) = %q, %v", v, ok)
	}
	if _, ok := c.Lookup("missing"); ok {
		t.Fatal("Lookup(missing) found a value")
	}
	if err := c.CheckUnused(); err != nil {
		t.Fatalf("CheckUnused: %v", err)
	}
}

func TestInterpolation(t *testing.T) {
	yaml := `
a: ${USER_NAME}
b: ${MISSING:fallback}
c: ${MISSING:${ALSO_MISSING:deep}}
d: $${literal}
e: ${a}-${base.url}
base:
  url: http://x
f: ${MISSING:}
`
	c := load(t, setup{files: map[string]string{"application.yaml": yaml}, env: []string{"USER_NAME=sam"}})
	type T struct{ A, B, C, D, E, F string }
	got := bindOK[T](t, c, "")
	want := T{"sam", "fallback", "deep", "${literal}", "sam-http://x", ""}
	if got != want {
		t.Fatalf("Bind = %+v, want %+v", got, want)
	}

	c = load(t, setup{files: map[string]string{"application.yaml": "a: ${b}\nb: ${a}"}})
	_, err := BindErr[struct{ A string }](c, "")
	wantErr(t, err, "reference cycle")

	c = load(t, setup{files: map[string]string{"application.yaml": "a: ${b"}})
	_, err = BindErr[struct{ A string }](c, "")
	wantErr(t, err, "unterminated")
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		parts []string
	}{
		{"yaml syntax", map[string]string{"application.yaml": "a: &x 1"}, []string{"application.yaml:1:4: anchors"}},
		{"yaml root", map[string]string{"application.yaml": "- a"}, []string{"must be a mapping"}},
		{"yml rejected", map[string]string{"application.yml": "a: 1"}, []string{"rename it to application.yaml"}},
		{"json syntax", map[string]string{"application.json": `{"a": }`}, []string{"application.json"}},
		{"json duplicate", map[string]string{"application.json": `{"a": 1, "a": 2}`}, []string{"duplicate"}},
		{"json root", map[string]string{"application.json": `[1]`}, []string{"must be an object"}},
		{"json trailing", map[string]string{"application.json": `{} {}`}, []string{"unexpected content"}},
		{"dotenv syntax", map[string]string{".env": "A"}, []string{".env:1: expected '='"}},
		{"empty key segment", map[string]string{"application.yaml": "a..b: 1"}, []string{`invalid key "a..b"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tryLoad(setup{files: tt.files, dotenv: DotEnvAlways})
			wantErr(t, err, tt.parts...)
		})
	}
}

func TestJSON(t *testing.T) {
	c := load(t, setup{files: map[string]string{"application.json": `{
  "server": {"port": 8080, "tls": {"enabled": true}, "empty": {}},
  "hosts": ["a", "b"],
  "nothing": null,
  "ratio": 1.5e2
}`}})
	type T struct {
		Server struct {
			Port  int
			TLS   struct{ Enabled bool }
			Empty map[string]string
		}
		Hosts   []string
		Nothing string
		Ratio   float64
	}
	got := bindOK[T](t, c, "")
	if got.Server.Port != 8080 || !got.Server.TLS.Enabled || got.Server.Empty == nil || len(got.Server.Empty) != 0 ||
		!reflect.DeepEqual(got.Hosts, []string{"a", "b"}) || got.Ratio != 150 {
		t.Fatalf("Bind = %+v", got)
	}
	if err := c.CheckUnused(); err != nil {
		t.Fatalf("CheckUnused: %v", err)
	}
}

func TestSecretDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "datasource.url"), "postgres://a\r\n")
	writeFile(t, filepath.Join(dir, "datasource_password"), "pw\n")
	writeFile(t, filepath.Join(dir, ".hidden"), "x")
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	writeFile(t, outside, "stolen")
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := tryLoad(setup{secrets: []string{dir}})
	wantErr(t, err, "escape")

	if err := os.Remove(filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	c := load(t, setup{secrets: []string{dir}})
	type DS struct {
		URL      string
		Password Secret[string]
	}
	got := bindOK[DS](t, c, "datasource")
	if got.URL != "postgres://a" || got.Password.Value() != "pw" {
		t.Fatalf("Bind = %+v", got)
	}
	for _, e := range c.Entries() {
		if e.Value != "******" {
			t.Fatalf("secret file value shown: %+v", e)
		}
	}
}

func TestSecretNeverPrinted(t *testing.T) {
	s := NewSecret("hunter2")
	type wrapper struct{ P Secret[string] }
	w := wrapper{s}
	for _, out := range []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x %d", s, s, s, s, s, s, s),
		fmt.Sprintf("%v %+v %#v", w, w, w), s.String(), s.GoString(),
	} {
		if strings.Contains(out, "hunter2") {
			t.Fatalf("fmt leaked the secret: %s", out)
		}
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "p", s, "w", w)
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "p", s)
	if strings.Contains(buf.String(), "hunter2") {
		t.Fatalf("slog leaked the secret: %s", buf.String())
	}
	j, err := json.Marshal(w)
	if err != nil || strings.Contains(string(j), "hunter2") {
		t.Fatalf("json leaked the secret: %s, %v", j, err)
	}
	if s.Value() != "hunter2" {
		t.Fatal("Value lost the secret")
	}
}

func TestKebab(t *testing.T) {
	for in, want := range map[string]string{
		"Name": "name", "MaxConns": "max-conns", "URL": "url", "HTTPPort": "http-port",
		"ID": "id", "UserID": "user-id", "S3Bucket": "s3-bucket",
	} {
		if got := kebab(in); got != want {
			t.Errorf("kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtraSourceError(t *testing.T) {
	_, err := tryLoad(setup{extra: []Source{failingSource{}}})
	wantErr(t, err, "source broken: down")
}

type failingSource struct{}

func (failingSource) Name() string                          { return "broken" }
func (failingSource) Load(context.Context) ([]Entry, error) { return nil, errors.New("down") }

func FuzzBindScalar(f *testing.F) {
	for _, s := range []string{"", "1", "-1", "1e3", "true", "1h", "a,b", "${X:1}", "$${", "${"} {
		f.Add(s)
	}
	type T struct {
		S string
		I int
		U uint8
		F float64
		B bool
		D time.Duration
		L []int
	}
	f.Fuzz(func(t *testing.T, v string) {
		c, err := tryLoad(setup{env: []string{
			"TENON_S=" + v, "TENON_I=" + v, "TENON_U=" + v, "TENON_F=" + v,
			"TENON_B=" + v, "TENON_D=" + v, "TENON_L=" + v,
		}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = BindErr[T](c, "")
	})
}

func TestRequiredError(t *testing.T) {
	type Required struct {
		URL  string `validate:"required"`
		Name string `validate:"required"`
		Port int
	}
	c := load(t, setup{files: map[string]string{"application.yaml": "url:\nport: ten\n"}})
	_, err := BindErr[Required](c, "")
	var keys []string
	var visit func(error)
	visit = func(err error) {
		if re, ok := err.(*RequiredError); ok {
			keys = append(keys, re.Key)
			return
		}
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				visit(e)
			}
		}
	}
	visit(err)
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"name", "url"}) {
		t.Errorf("required keys %v in %v", keys, err)
	}
	if !strings.Contains(err.Error(), "not a valid int") {
		t.Errorf("the other error is lost: %v", err)
	}
	var re *RequiredError
	if !errors.As(err, &re) || re.Origin == "" {
		t.Errorf("errors.As: %+v", re)
	}
}

func TestCheckUnusedReturnsUnknownKeyErrors(t *testing.T) {
	c := load(t, setup{
		files: map[string]string{"application.yaml": "mail:\n  smtp:\n    host: h\n"},
		env:   []string{"TENON_MAIL_FROM=x"},
	})
	err := c.CheckUnused()
	var key, env *UnknownKeyError
	var visit func(error)
	visit = func(e error) {
		if u, ok := e.(*UnknownKeyError); ok {
			if u.Key != "" {
				key = u
			} else {
				env = u
			}
		}
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, x := range j.Unwrap() {
				visit(x)
			}
		}
	}
	visit(err)
	if key == nil || key.Key != "mail.smtp.host" || key.Error() != "application.yaml:3:11: unknown key mail.smtp.host" {
		t.Errorf("key error = %#v (%v)", key, key)
	}
	if env == nil || env.Var != "TENON_MAIL_FROM" || env.Error() != "env TENON_MAIL_FROM: no configuration key matches this variable" {
		t.Errorf("env error = %#v (%v)", env, env)
	}
}

// TENON_EDITOR is for tenon dev: an application started with it in the
// environment, as from a shell profile, does not refuse it.
func TestEditorVarIsReserved(t *testing.T) {
	c := load(t, setup{env: []string{"TENON_EDITOR=idea://open?file={file}"}})
	if err := c.CheckUnused(); err != nil {
		t.Fatal(err)
	}
}

// TENON_DEV_SOCKET is set by tenon dev for dev builds to send it events.
func TestDevSocketIsReserved(t *testing.T) {
	c := load(t, setup{env: []string{"TENON_DEV_SOCKET=/tmp/dev.sock"}})
	if err := c.CheckUnused(); err != nil {
		t.Fatal(err)
	}
}

// DotEnvFS is where .env files are read, apart from the application files.
func TestDotEnvFS(t *testing.T) {
	type T struct{ A, B string }
	c, err := Load(context.Background(), Options{
		Profiles: []string{"dev"},
		FS:       fstest.MapFS{".env": {Data: []byte("TENON_A=embedded\n")}},
		DotEnvFS: fstest.MapFS{".env": {Data: []byte("TENON_B=workdir\n")}},
		Env:      []string{}, Args: []string{}, SecretDirs: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := bindOK[T](t, c, ""); got.A != "" || got.B != "workdir" {
		t.Errorf("got %+v, want only B from DotEnvFS", got)
	}
}
