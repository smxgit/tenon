//go:build !tenondev

package tenon

import (
	"net/http"

	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/web"
)

// devAPI is nil: only builds with the tenondev tag serve the dev API.
func devAPI(*App, *config.Config, *web.Router) http.Handler { return nil }

// devSetup does nothing: only builds with the tenondev tag capture e-mail.
func devSetup(*App, *config.Config, []string) {}
