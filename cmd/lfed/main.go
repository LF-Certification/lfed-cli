package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"go.ed.linuxfoundation.org/lfed/internal/build"
	"go.ed.linuxfoundation.org/lfed/internal/cmd/root"
	"go.ed.linuxfoundation.org/lfed/internal/cmd/version"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func main() {
	os.Exit(run())
}

func run() (code int) {
	f := cmdutil.New(build.Version)
	defer func() {
		if r := recover(); r != nil {
			reportCrash(f.IOStreams.ErrOut, r, os.Args[1:], f.Debug, debug.Stack())
			code = clierr.ExitError
		}
	}()

	ctx, signalExit, stop := clierr.WithSignals(context.Background())
	defer stop()

	f.Token = cmdutil.TokenResolver(f)
	err := root.Run(ctx, f, os.Args[1:])
	if err == nil {
		return clierr.ExitOK
	}

	var exit *pluginmgr.ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	if signal := signalExit(); signal != 0 {
		if !errors.Is(err, context.Canceled) {
			clierr.Print(f.IOStreams.ErrOut, "lfed", err, f.WantsJSON())
		}
		return signal
	}
	clierr.Print(f.IOStreams.ErrOut, "lfed", err, f.WantsJSON())
	return clierr.ExitCode(err)
}

// reportCrash tells the user that the failure is a bug in lfed and gives
// the facts that a bug report needs. The stack trace needs --verbose.
func reportCrash(w io.Writer, panicValue any, args []string, verbose bool, stack []byte) {
	fmt.Fprintf(w, "lfed: internal error: %v\n", panicValue)
	fmt.Fprintln(w, "This is a bug in lfed, not a mistake in the command.")
	fmt.Fprintf(w, "version: %s\n", version.Text(build.Version))
	fmt.Fprintf(w, "command: lfed %s\n", strings.Join(args, " "))
	fmt.Fprintf(w, "report:  %s/new\n", root.IssuesURL)
	if verbose {
		fmt.Fprintf(w, "\n%s", stack)
	} else {
		fmt.Fprintln(w, "Run the command again with --verbose for the stack trace.")
	}
}
