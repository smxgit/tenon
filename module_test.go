package tenon

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/smxgit/tenon/web"
)

// routeModule registers one public route.
type routeModule struct{}

func (routeModule) Install(a *App) error {
	a.GET("/m", (&store{rec: &recorder{}}).Greeting, web.Public())
	return nil
}

// failing is a module whose Install fails.
type failing struct{ err error }

func (f failing) Install(*App) error { return f.err }

// thing is what providing reports to the wiring.
type thing struct{}

type provider struct{}

func (provider) Install(a *App) error {
	a.Provide(&thing{})
	return nil
}

func inspectRoutes(t *testing.T, wire func(a *App) error) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := RunContext(context.Background(), wire,
		WithConfig(testConfig(baseYAML, "TENON_INSPECT=routes")),
		WithLogOutput(io.Discard), WithInspectOutput(&out))
	return out.String(), err
}

func TestInstallRunsDuringWiring(t *testing.T) {
	out, err := inspectRoutes(t, func(a *App) error {
		a.Install(routeModule{})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"/m"`) {
		t.Errorf("routes do not list /m:\n%s", out)
	}
}

func TestInstallErrorFailsStartup(t *testing.T) {
	boom := errors.New("boom")
	_, err := inspectRoutes(t, func(a *App) error {
		a.Install(failing{boom})
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "wiring:") || !strings.Contains(err.Error(), "install tenon.failing: boom") {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(err, boom) {
		t.Errorf("errors.Is(err, boom) = false")
	}
}

func TestInstallErrorsJoined(t *testing.T) {
	_, err := inspectRoutes(t, func(a *App) error {
		a.Install(failing{errors.New("first")})
		a.Install(failing{errors.New("second")})
		return errors.New("third")
	})
	for _, want := range []string{"first", "second", "third"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q in it", err, want)
		}
	}
}

func TestInstallProvidesBeforeNeed(t *testing.T) {
	_, err := inspectRoutes(t, func(a *App) error {
		a.Install(provider{})
		_ = a.Need[*thing]()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A panic in the wiring, such as Need of what a failed Install should have
// provided, keeps the Install error: it says why.
func TestInstallErrorKeptOnPanic(t *testing.T) {
	_, err := inspectRoutes(t, func(a *App) error {
		a.Install(failing{errors.New("mail.smtp.host is required")})
		a.Need[*strings.Builder]()
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "mail.smtp.host is required") || !strings.Contains(err.Error(), "strings.Builder") {
		t.Errorf("err = %v", err)
	}
}
