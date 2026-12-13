//go:build embedfrontend

package main

import (
	"embed"
	"io/fs"
)

// Release builds (make backend, the release workflow) build with
// -tags embedfrontend, which puts the built Vue app in the binary. The
// frontend has to be built first.
//
//go:embed all:frontend/dist
var embeddedFrontend embed.FS

func frontendFS() fs.FS {
	sub, err := fs.Sub(embeddedFrontend, "frontend/dist")
	if err != nil {
		panic(err)
	}
	return sub
}
