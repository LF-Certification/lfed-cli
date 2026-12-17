package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// Token returns an access token for the active context. It runs
// "lfed auth token". When lfed fails, the error keeps the code and the
// "run:" command of the lfed error, so the plugin exits as lfed did.
func Token(ctx context.Context) (string, error) {
	exe := os.Getenv("LFED_REEXEC")
	if exe == "" {
		exe = "lfed"
	}
	var stdout, stderr bytes.Buffer
	// #nosec G204,G702 -- invokes the host lfed binary from LFED_REEXEC or PATH with fixed args
	cmd := exec.CommandContext(ctx, exe, "auth", "token")
	cmd.Stdin = nil
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", hostError(exe, exitErr, stderr.String())
		}
		return "", fmt.Errorf("run %s auth token: %w", exe, err)
	}
	tok := strings.TrimSpace(stdout.String())
	if tok == "" {
		return "", clierr.Errorf(clierr.AuthRequired, "%s auth token printed no token", exe).WithRun("lfed auth login")
	}
	return tok, nil
}

// hostError rebuilds the lfed error from its plain form on stderr:
// "lfed: <message>" and an optional "run: <command>" line.
func hostError(exe string, exit *exec.ExitError, stderr string) error {
	var message []string
	var run string
	for line := range strings.Lines(strings.TrimSpace(stderr)) {
		line = strings.TrimRight(line, "\r\n")
		if command, ok := strings.CutPrefix(line, "run: "); ok {
			run = command
			continue
		}
		message = append(message, line)
	}
	msg := strings.TrimPrefix(strings.Join(message, "\n"), "lfed: ")
	if msg == "" {
		msg = fmt.Sprintf("%s auth token: %s", exe, exit)
	}
	return &clierr.Error{Code: clierr.CodeForExit(exit.ExitCode()), Err: errors.New(msg), Run: run}
}
