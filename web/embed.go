// Package web holds the embedded web UI assets.
package web

import "embed"

// FS contains the built UI under dist/. It holds only .gitkeep until the UI is built.
//
//go:embed all:dist
var FS embed.FS
