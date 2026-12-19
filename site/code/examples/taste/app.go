// Package taste is the code of the Introduction page.
package taste

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

// #region wire
// Wire is the whole application: it says which page answers which URL.
func Wire(a *tenon.App) error {
	a.Page("/", Hello("Ada"), web.Public())
	return nil
}

// #endregion wire
