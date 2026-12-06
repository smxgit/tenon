package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestNoReflectionPerRequest is the exit check of v0.4: it profiles the
// server while it answers JSON API calls, a form and errors, and fails if
// a sampled stack of a request handler runs package reflect. HTML pages
// are left out: html/template evaluates templates by reflection (templ
// views do not).
func TestNoReflectionPerRequest(t *testing.T) {
	if testing.Short() {
		t.Skip("profiles for a few seconds")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	base := start(t, "dev")
	work := func(c *client) {
		resp, body := c.call("POST", "/api/notes", "application/json", `{"title":"a <b>","body":"x"}`)
		if resp.StatusCode != 201 {
			t.Errorf("create = %d %s", resp.StatusCode, body)
			return
		}
		var n Note
		if err := json.Unmarshal([]byte(body), &n); err != nil {
			t.Error(err)
			return
		}
		id := n.ID.String()
		for _, call := range []struct {
			method, path, ct, body string
			status                 int
		}{
			{"GET", "/api/notes", "", "", 200},
			{"GET", "/api/notes/" + id, "", "", 200},
			{"PUT", "/api/notes/" + id, "application/json", `{"title":"b","body":"y"}`, 200},
			{"PUT", "/api/notes/" + id, "application/json", `{"title":""}`, 422},
			{"POST", "/api/notes", "application/json", `{"title":"x","nope":1}`, 400},
			{"GET", "/api/notes/not-a-uuid", "", "", 404},
			{"DELETE", "/api/notes/" + id, "", "", 204},
		} {
			if resp, body := c.call(call.method, call.path, call.ct, call.body); resp.StatusCode != call.status {
				t.Errorf("%s %s = %d %s", call.method, call.path, resp.StatusCode, body)
				return
			}
		}
		if resp, body := c.form("/notes", url.Values{"title": {""}}); resp.StatusCode != 200 && resp.StatusCode != 422 {
			t.Errorf("form = %d %s", resp.StatusCode, body)
		}
	}
	// Several clients keep the server busy, so that the profile samples
	// request handling rather than waiting.
	// One transport that keeps a connection per client: the default keeps
	// two per host, and the others would exhaust the local ports.
	tr := &http.Transport{MaxIdleConnsPerHost: 16}
	t.Cleanup(tr.CloseIdleConnections)
	clients := make([]*client, 8)
	for i := range clients {
		clients[i] = signup(t, base, fmt.Sprintf("user%d@example.com", i))
		clients[i].http.Transport = tr
		work(clients[i]) // warm up: caches, pools, first allocations
	}

	// Profile in rounds until enough samples of request handling are in:
	// CPU profiling signals are uneven on some systems (macOS).
	handled := 0
	for round := 0; handled < 300 && round < 10 && !t.Failed(); round++ {
		n := profileRound(t, clients, work)
		t.Logf("round %d: %d samples of request handling", round, n)
		handled += n
	}
	if handled < 100 {
		t.Fatalf("only %d samples of request handling: the profile says nothing", handled)
	}
	t.Logf("%d samples of request handling, none in reflect or encoding/json/v2", handled)
}

// profileRound profiles two seconds of requests and checks the stacks of
// request handlers; it returns how many it saw.
func profileRound(t *testing.T, clients []*client, work func(*client)) int {
	t.Helper()
	file := filepath.Join(t.TempDir(), "cpu.pprof")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	// 1000 samples a second rather than 100: StartCPUProfile keeps a rate
	// already set (and says so on stderr).
	runtime.SetCPUProfileRate(1000)
	if err := pprof.StartCPUProfile(f); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Go(func() {
			for time.Now().Before(deadline) && !t.Failed() {
				work(c)
			}
		})
	}
	wg.Wait()
	pprof.StopCPUProfile()
	f.Close()

	out, err := exec.Command("go", "tool", "pprof", "-traces", file).CombinedOutput()
	if err != nil {
		t.Fatalf("pprof: %v\n%s", err, out)
	}
	handled := 0
	for trace := range strings.SplitSeq(string(out), "-----------+-------------------------------------------------------") {
		if !strings.Contains(trace, "net/http.serverHandler.ServeHTTP") {
			continue
		}
		handled++
		// json/v2 frames run its reflection-based arshalers; generated
		// codecs only call jsontext.
		if reflective(trace) && !htmlTemplate(trace) {
			t.Errorf("reflection while serving a request:\n%s", trace)
		}
	}
	return handled
}

// jsonOptions are functions of encoding/json/v2 that read or build
// options, without reflection: generated codecs call them.
var jsonOptions = []string{"GetOption", "RejectUnknownMembers", "Deterministic", "DefaultOptionsV2", "JoinOptions"}

// drivers are the SQL drivers: their own code may reflect (pgx looks up a
// scan plan by the destination's type), which is theirs, not Tenon's. A
// reflect call made directly from one of them is allowed; one reached
// through database/sql's conversions, or from Tenon or generated code, is
// not.
var drivers = []string{" github.com/jackc/", " github.com/go-sql-driver/", " modernc.org/"}

// reflective reports a stack in package reflect, or in encoding/json/v2
// beyond its options (its arshalers walk values by reflection). The
// trace lists the innermost frame first.
func reflective(trace string) bool {
	inReflect := false
	for line := range strings.Lines(trace) {
		if strings.Contains(line, " reflect.") {
			inReflect = true
			continue
		}
		if inReflect {
			// The first frame outside reflect is its caller.
			return !slices.ContainsFunc(drivers, func(d string) bool { return strings.Contains(line, d) })
		}
		_, fn, ok := strings.Cut(line, " encoding/json/v2.")
		if ok && !slices.ContainsFunc(jsonOptions, func(o string) bool { return strings.HasPrefix(fn, o) }) {
			return true
		}
	}
	return inReflect
}

// htmlTemplate reports a stack in html/template or text/template, the
// documented exception (the form's error page).
func htmlTemplate(trace string) bool {
	return bytes.Contains([]byte(trace), []byte("text/template.")) || bytes.Contains([]byte(trace), []byte("html/template."))
}
