// Package localreview holds the files the server embeds: the review UI, built from web/ into
// web/dist/ (committed, so `go install` needs no Node).
package localreview

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var dist embed.FS

// Assets is web/dist: index.html, and the files it loads under assets/.
var Assets = func() fs.FS {
	sub, err := fs.Sub(dist, "web/dist")
	if err != nil {
		panic(err)
	}
	return sub
}()
