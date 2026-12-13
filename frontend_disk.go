//go:build !embedfrontend

package main

import (
	"io/fs"
	"os"
)

// Without the embedfrontend tag (go test, go run, editors) the app is
// served from frontend/dist on disk, so Go builds don't need the frontend
// built first.
func frontendFS() fs.FS {
	return os.DirFS("frontend/dist")
}
