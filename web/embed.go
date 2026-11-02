// Package web embeds the built Vue admin UI into the binary.
package web

import "embed"

// FS contains the Vite build output. Rebuild it with `make build-web` after changing
// anything under web/src.
//
//go:embed dist
var FS embed.FS
