// Package version says which asentry this is.
package version

import "runtime/debug"

// Repo is where asentry's source and docs are.
const Repo = "https://github.com/ysmood/asentry"

// Version is this asentry's release tag, like v1.2.3, which a release build is
// stamped with (see .goreleaser.yaml).
var Version = ""

// Describe names this asentry's version for people: its release, or what the
// build recorded otherwise.
func Describe() string {
	if Version != "" {
		return Version
	}

	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}

	return "(devel)"
}
