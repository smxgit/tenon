package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/site/code/sitetest"
)

// about starts the example with env and keys and returns /about.
func about(t *testing.T, o sitetest.Options) string {
	t.Helper()
	o.Assets = assets
	app, err := sitetest.Launch(t, wire, o)
	if err != nil {
		t.Fatal(err)
	}
	code, body := sitetest.Get(t, app.URL+"/about")
	if code != 200 {
		t.Fatalf("GET /about = %d %s", code, body)
	}
	return body
}

// Each source overrides the ones before it: application.yaml, the
// profile's file, the environment, then the command line.
func TestPrecedence(t *testing.T) {
	dev := []string{"TENON_PROFILE=dev"}
	for _, tc := range []struct {
		name string
		o    sitetest.Options
		want string
	}{
		{"profile file", sitetest.Options{Env: dev}, `"Greeting":"Hello from dev"`},
		{"environment", sitetest.Options{Env: append(dev, "TENON_SHOP_GREETING=Hello from env")}, `"Greeting":"Hello from env"`},
		{"command line", sitetest.Options{Env: append(dev, "TENON_SHOP_GREETING=Hello from env"), Keys: []string{"shop.greeting=Hello from flag"}}, `"Greeting":"Hello from flag"`},
	} {
		if body := about(t, tc.o); !strings.Contains(body, tc.want) {
			t.Errorf("%s: %s, want %s", tc.name, body, tc.want)
		}
	}
}

// Defaults fill what the files leave out; ${NAME:default} reads the
// environment.
func TestDefaultsAndInterpolation(t *testing.T) {
	body := about(t, sitetest.Options{})
	for _, want := range []string{`"PageSize":20`, `"Name":"Corner shop"`, `"PublicURL":"http://localhost:8080"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	body = about(t, sitetest.Options{Env: []string{"TENON_PROFILE=dev", "PUBLIC_URL=https://shop.example.com"}})
	if !strings.Contains(body, `"PublicURL":"https://shop.example.com"`) {
		t.Errorf("PUBLIC_URL not read: %s", body)
	}
}

// In production the key comes from the environment or a secret file;
// without it, the application does not start.
func TestRequiredInProduction(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Env: []string{"TENON_PROFILE=prod"}})
	if err == nil || !strings.Contains(err.Error(), "shop.api-key") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
	body := about(t, sitetest.Options{Env: []string{"TENON_PROFILE=prod", "TENON_SHOP_API_KEY=live-key"}})
	if strings.Contains(body, "live-key") || !strings.Contains(body, `"APIKey":"******"`) {
		t.Errorf("about = %s", body)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "shop.api-key"), []byte("file-key\n"), 0o600)
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Env: []string{"TENON_PROFILE=prod"}, SecretDirs: []string{dir}})
	if err != nil {
		t.Fatalf("with a secret file: %v", err)
	}
	if strings.Contains(app.Logs.String(), "file-key") || !strings.Contains(app.Logs.String(), `api_key=******`) && !strings.Contains(app.Logs.String(), `"api_key":"******"`) {
		t.Errorf("logs:\n%s", app.Logs.String())
	}
}

// A secret prints as ******, whatever the format.
func TestSecretHidden(t *testing.T) {
	s := config.NewSecret("live-key")
	for _, f := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		if got := fmt.Sprintf(f, s); strings.Contains(got, "live-key") {
			t.Errorf("%s gives %s", f, got)
		}
	}
	if pay(ShopConfig{APIKey: s}) != "live-key" {
		t.Error("Value does not give the key")
	}
}

// A key nobody reads stops the start, with the file and the line.
func TestUnknownKey(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Keys: []string{"shop.greting=Hi"}})
	if err == nil || !strings.Contains(err.Error(), "shop.greting") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
}

// The same typo in a file names the file and its line.
func TestUnknownKeyInFile(t *testing.T) {
	yaml, _ := assets.ReadFile("config/application.yaml")
	typo := strings.Replace(string(yaml), "  greeting: \"Hello\"\n", "  greeting: \"Hello\"\n  greting: \"Hi\"\n", 1)
	files := fstest.MapFS{
		"config/application.yaml":     {Data: []byte(typo)},
		"config/application-dev.yaml": {Data: must(assets.ReadFile("config/application-dev.yaml"))},
	}
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: files})
	if err == nil || !strings.Contains(err.Error(), "application.yaml:7") || !strings.Contains(err.Error(), "shop.greting") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// A value of the wrong type stops the start too.
func TestWrongType(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Keys: []string{"shop.page-size=ten"}})
	if err == nil || !strings.Contains(err.Error(), "shop.page-size") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
}

// The files the page shows let `TENON_PROFILE=dev go run .` start: they
// leave server.addr to its loopback default, which plain HTTP needs.
func TestDevAddressIsLoopback(t *testing.T) {
	files, err := fs.Sub(assets, "config")
	if err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(t.Context(), config.Options{
		Profiles: []string{"dev"}, FS: files, Env: []string{}, Args: []string{}, SecretDirs: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if addr, ok := c.Lookup("server.addr"); ok {
		t.Errorf("server.addr = %q, from the files: plain HTTP refuses a non-loopback address", addr)
	}
}
