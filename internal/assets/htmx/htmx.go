// Package htmx embeds the htmx library (https://htmx.org, 0BSD licence).
// Its origin and digests are recorded in assets.lock at the repository root.
package htmx

import _ "embed"

// Version is the embedded htmx version.
const Version = "4.0.2"

// Script is htmx.min.js.
//
//go:embed htmx.min.js
var Script []byte

// SSE is the hx-sse extension, hx-sse.min.js from the same release.
//
//go:embed hx-sse.min.js
var SSE []byte
