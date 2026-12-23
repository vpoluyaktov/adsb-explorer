// Package web holds the embedded web UI assets.
package web

import "embed"

// FS contains the UI files under static/.
//
//go:embed static
var FS embed.FS
