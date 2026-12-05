// Package tenon embeds Tenon's own assets.
package tenon

import _ "embed"

// Favicon is the default favicon of HTML applications (SVG).
//
//go:embed favicon.svg
var Favicon []byte
