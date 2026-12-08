package auth

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func writeScript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires /bin/sh")
	}
	p := filepath.Join(t.TempDir(), "fake-lfed")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTokenReexecsHost(t *testing.T) {
	t.Setenv("LFED_REEXEC", writeScript(t, `[ "$1 $2" = "auth token" ] || exit 9; printf '  tok-123\n'`))
	tok, err := Token(context.Background())
	if err != nil || tok != "tok-123" {
		t.Fatalf("got %q, %v", tok, err)
	}
}

func TestTokenKeepsTheHostErrorCodeAndCommand(t *testing.T) {
	t.Setenv("LFED_REEXEC", writeScript(t, `printf 'lfed: not logged in to dev\nrun: lfed auth login\n' >&2; exit 3`))
	_, err := Token(context.Background())
	if err == nil || err.Error() != "not logged in to dev" {
		t.Fatalf("got %v", err)
	}
	if clierr.CodeOf(err) != clierr.AuthRequired || clierr.RunOf(err) != "lfed auth login" {
		t.Fatalf("code %s run %q", clierr.CodeOf(err), clierr.RunOf(err))
	}
}

// An lfed before 0.5 exits 1 and puts the command in the message.
func TestTokenReportsOldHostStderr(t *testing.T) {
	t.Setenv("LFED_REEXEC", writeScript(t, `echo 'lfed: not logged in; run "lfed auth login"' >&2; exit 1`))
	_, err := Token(context.Background())
	if err == nil || err.Error() != `not logged in; run "lfed auth login"` || clierr.CodeOf(err) != clierr.General {
		t.Fatalf("got %v (%s)", err, clierr.CodeOf(err))
	}
}

func TestTokenMissingBinary(t *testing.T) {
	t.Setenv("LFED_REEXEC", filepath.Join(t.TempDir(), "missing"))
	if _, err := Token(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}
