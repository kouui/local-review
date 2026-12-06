package main

import "runtime/debug"

// version is the release's version, set at link time by goreleaser (-X main.version=...).
var version = ""

// versionString is the release version; else, for `go install ...@<ref>`, the module version Go
// recorded; else "dev" (a build from a checkout), with the commit when Go recorded one.
func versionString() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 12 {
			return "dev (" + s.Value[:12] + ")"
		}
	}
	return "dev"
}
