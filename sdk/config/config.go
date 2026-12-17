package config

import (
	"context"
	"os"
	"strings"
	"sync/atomic"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// Runtime holds per-invocation CLI flags and environment defaults without
// process-global mutable state. plugin.Prepare attaches it to the command
// context so subcommands and SDK helpers (such as httpc) read invocation
// settings safely across concurrent runs and tests.
type Runtime struct {
	Verbose bool
	Quiet   bool
	NoColor bool
	JSON    bool
	JQ      string
}

// Debug reports whether debug output on stderr is enabled.
func (r Runtime) Debug() bool { return r.Verbose }

// IsQuiet reports whether non-error stderr output should be suppressed.
// Verbose overrides Quiet.
func (r Runtime) IsQuiet() bool { return !r.Verbose && r.Quiet }

// WantsJSON reports whether structured JSON output was requested via --json
// or --jq.
func (r Runtime) WantsJSON() bool { return r.JSON || r.JQ != "" }

// RuntimeFromEnv constructs a Runtime from the lfed environment variables.
func RuntimeFromEnv() Runtime {
	verbose := os.Getenv("LFED_DEBUG") != ""
	quiet := !verbose && os.Getenv("LFED_QUIET") != ""
	_, noColor := os.LookupEnv("NO_COLOR")
	jqExpr := os.Getenv("LFED_JQ")
	jsonOut := strings.EqualFold(strings.TrimSpace(os.Getenv("LFED_OUTPUT")), "json") || jqExpr != ""
	return Runtime{
		Verbose: verbose,
		Quiet:   quiet,
		NoColor: noColor,
		JSON:    jsonOut,
		JQ:      jqExpr,
	}
}

type runtimeKey struct{}

// WithRuntime returns a child context carrying rt.
func WithRuntime(ctx context.Context, rt Runtime) context.Context {
	return context.WithValue(ctx, runtimeKey{}, rt)
}

// RuntimeFromContext returns the Runtime stored in ctx, if any.
func RuntimeFromContext(ctx context.Context) (Runtime, bool) {
	if ctx == nil {
		return Runtime{}, false
	}
	rt, ok := ctx.Value(runtimeKey{}).(Runtime)
	return rt, ok
}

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

// SetFlags records the --verbose and --quiet flags in process-global state.
//
// Deprecated: Use plugin.RuntimeFrom(cmd) or config.RuntimeFromContext(ctx)
// instead. Process-global flag state leaks across tests and prevents parallel
// execution.
func SetFlags(verbose, quiet bool) {
	verboseFlag.Store(verbose)
	quietFlag.Store(quiet)
}

// Debug reports whether debug detail on stderr is enabled via the environment
// (LFED_DEBUG) or legacy SetFlags. Prefer plugin.RuntimeFrom(cmd).Debug() or
// config.RuntimeFromContext(ctx) for per-invocation --verbose flag state.
func Debug() bool { return verboseFlag.Load() || os.Getenv("LFED_DEBUG") != "" }

// Quiet reports whether non-error stderr output is suppressed via the
// environment (LFED_QUIET) or legacy SetFlags. Debug overrides it. Prefer
// plugin.RuntimeFrom(cmd).IsQuiet() or config.RuntimeFromContext(ctx) for
// per-invocation --quiet flag state.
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
