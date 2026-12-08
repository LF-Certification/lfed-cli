package config

import (
	"os"
	"strings"
	"sync/atomic"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func Context() (string, error) {
	return require("LFED_CONTEXT")
}

func APIBaseURL() (string, error) {
	v, err := require("LFED_API_BASE_URL")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(v, "/"), nil
}

var verboseFlag, quietFlag atomic.Bool

// SetFlags records the --verbose and --quiet flags of the plugin command
// line. plugin.Serve calls it after cobra parses the flags, before the
// command runs. Debug and Quiet called earlier see the environment only.
func SetFlags(verbose, quiet bool) {
	verboseFlag.Store(verbose)
	quietFlag.Store(quiet)
}

// Debug reports whether the plugin prints debug detail on stderr: the
// user gave --verbose, or lfed set LFED_DEBUG.
func Debug() bool { return verboseFlag.Load() || os.Getenv("LFED_DEBUG") != "" }

// Quiet reports whether the plugin prints errors only on stderr: the user
// gave --quiet, or lfed set LFED_QUIET. Debug overrides it. A plugin MUST
// NOT print a receipt, a hint or a progress line on stderr when it is true.
func Quiet() bool {
	return !Debug() && (quietFlag.Load() || os.Getenv("LFED_QUIET") != "")
}

// require returns the value that lfed sets for a plugin. A missing value
// is a usage error. Under lfed it means that no context is set. Without
// lfed it means that the plugin did not start through lfed.
func require(name string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	if os.Getenv("LFED_REEXEC") != "" {
		return "", clierr.New(clierr.Usage, "no context is set").WithRun("lfed context use <dev|staging|prod>")
	}
	return "", clierr.Errorf(clierr.Usage, "%s is not set; run this plugin through \"lfed <plugin>\"", name)
}
