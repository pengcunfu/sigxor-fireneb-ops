// Package docs embeds the OpenAPI document and the markdown docs served by the
// web UI.
package docs

import "embed"

//go:embed openapi.yaml
var OpenAPI []byte

// FS holds the markdown documentation exposed at /api/docs/{name}.
//
//go:embed *.md
var FS embed.FS
