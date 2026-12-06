// Package localreview holds the files the server embeds: the review UI and the vendored
// highlight.js it loads. They stay at the repo root, where the Python version and
// test_highlight.js also read them.
package localreview

import "embed"

// Assets contains ui.html and vendor/*.
//
//go:embed ui.html vendor
var Assets embed.FS
