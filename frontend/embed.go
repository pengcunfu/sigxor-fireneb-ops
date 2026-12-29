// Package frontend embeds the built Vue admin UI into the binary.
package frontend

import "embed"

// FS contains the Vite build output. Rebuild it with `make build-web` after changing
// anything under frontend/src.
//
//go:embed dist
var FS embed.FS
