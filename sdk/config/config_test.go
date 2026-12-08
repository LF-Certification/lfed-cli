package config

import (
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func TestContext(t *testing.T) {
	t.Setenv("LFED_CONTEXT", "staging")
	got, err := Context()
	if err != nil || got != "staging" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// Under lfed a missing value means that no context is set. The message
// names the cause, not the variable, and the command that corrects it.
func TestContextMissingUnderLfed(t *testing.T) {
	t.Setenv("LFED_CONTEXT", "")
	t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
	_, err := Context()
	if err == nil || err.Error() != "no context is set" || clierr.CodeOf(err) != clierr.Usage || !strings.HasPrefix(clierr.RunOf(err), "lfed context use") {
		t.Fatalf("got %v, run %q", err, clierr.RunOf(err))
	}
}

func TestContextMissingWithoutLfed(t *testing.T) {
	t.Setenv("LFED_CONTEXT", "")
	t.Setenv("LFED_REEXEC", "")
	_, err := Context()
	if err == nil || !strings.Contains(err.Error(), "LFED_CONTEXT") || !strings.Contains(err.Error(), `"lfed <plugin>"`) || clierr.CodeOf(err) != clierr.Usage {
		t.Fatalf("got %v", err)
	}
}

func TestAPIBaseURLTrimsSlash(t *testing.T) {
	t.Setenv("LFED_API_BASE_URL", "https://api.example.test/")
	got, err := APIBaseURL()
	if err != nil || got != "https://api.example.test" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestAPIBaseURLMissing(t *testing.T) {
	t.Setenv("LFED_API_BASE_URL", "")
	t.Setenv("LFED_REEXEC", "")
	_, err := APIBaseURL()
	if err == nil || !strings.Contains(err.Error(), "LFED_API_BASE_URL") {
		t.Fatalf("got %v", err)
	}
}

func TestDebug(t *testing.T) {
	t.Setenv("LFED_DEBUG", "")
	if Debug() {
		t.Fatal("debug on with empty var")
	}
	t.Setenv("LFED_DEBUG", "1")
	if !Debug() {
		t.Fatal("debug off with var set")
	}
}
