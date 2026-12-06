package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestDoctor runs tenon doctor on the example application.
func TestDoctor(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the example")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	t.Chdir("../../examples/crud")
	t.Setenv("TENON_DATASOURCE_URL", "") // restored after the test
	os.Unsetenv("TENON_DATASOURCE_URL")
	doctor := func(args ...string) (string, error) {
		var out, errs bytes.Buffer
		err := run(context.Background(), append([]string{"doctor"}, args...), &out, &errs)
		return out.String() + errs.String(), err
	}
	// prod: TLS off behind trusted proxies; the database URL comes at deploy time.
	out, err := doctor()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"ok    go ", "ok    server.tls.mode off, 3 trusted proxies", "provided at deploy time: datasource.url"} {
		if !strings.Contains(out, want) {
			t.Errorf("prod lacks %q:\n%s", want, out)
		}
	}
	t.Setenv("TENON_SECURITY_CSRF_OFF", "true")
	out, err = doctor()
	if err == nil || !strings.Contains(out, "FAIL  security.csrf.off") {
		t.Errorf("csrf off: %v\n%s", err, out)
	}
	os.Unsetenv("TENON_SECURITY_CSRF_OFF")
	out, err = doctor("--profile", "dev")
	if err == nil || !strings.Contains(out, "FAIL  profile dev") {
		t.Errorf("dev: %v\n%s", err, out)
	}
}

func TestDoctorChecks(t *testing.T) {
	for _, c := range []struct {
		report   doctorReport
		fail     bool
		contains string
	}{
		{doctorReport{Profiles: []string{"prod"}, TLSMode: "files"}, false, "ok    server.tls.mode files"},
		{doctorReport{Profiles: []string{"prod"}}, true, "FAIL  server.tls.mode is not set"},
		{doctorReport{Profiles: []string{"prod"}, TLSMode: "off"}, true, "FAIL  server.tls.mode off without server.trusted-proxies"},
		{doctorReport{Profiles: []string{"prod"}, TLSMode: "local"}, true, "FAIL  server.tls.mode local"},
		{doctorReport{Profiles: []string{"prod"}, TLSMode: "acme", LogLevel: "debug"}, false, "warn  log.level debug"},
	} {
		var out bytes.Buffer
		failed := checkDoctor(c.report, &out)
		if failed != c.fail || !strings.Contains(out.String(), c.contains) {
			t.Errorf("%+v: failed %v\n%s", c.report, failed, out.String())
		}
	}
}

func TestDoctorOrphanKey(t *testing.T) {
	r := doctorReport{Profiles: []string{"prod"}, TLSMode: "files", Unknown: []unknownKey{
		{Key: "datasource.max-open-conns", Origin: "application-prod.yaml:3:19"},
		{Var: "TENON_SERVER_TLS_ACME_EMAIL", Origin: "env TENON_SERVER_TLS_ACME_EMAIL"},
		{Key: "foo.bar", Origin: "application.yaml:9:8"},
	}}
	var out bytes.Buffer
	if !checkDoctor(r, &out) {
		t.Error("unknown keys do not fail")
	}
	for _, want := range []string{
		"FAIL  application-prod.yaml:3:19: unknown key datasource.max-open-conns: it belongs to mysql, pg or sqlite, none of which is installed (tenon add mysql, pg or sqlite)\n",
		"FAIL  env TENON_SERVER_TLS_ACME_EMAIL: no configuration key matches this variable: it belongs to acme, which is not installed (tenon add acme)\n",
		"FAIL  application.yaml:9:8: unknown key foo.bar\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
