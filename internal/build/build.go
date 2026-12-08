package build

import (
	"runtime"
	"runtime/debug"
)

// Version is the release version. The release build sets it with -ldflags.
var Version = "dev"

// Commit returns the short revision that the binary was built from, with
// "-dirty" for a tree with local changes. It returns "" for a build that
// carries no revision, such as a test binary.
func Commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var revision string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if revision != "" && dirty {
		revision += "-dirty"
	}
	return revision
}

// Platform returns the operating system and architecture of the binary.
func Platform() string { return runtime.GOOS + "/" + runtime.GOARCH }
