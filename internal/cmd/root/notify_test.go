package root

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"go.ed.linuxfoundation.org/lfed/internal/authflow"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
)

func TestUpdateNotice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name": "v0.2.0"}`)
	}))
	defer srv.Close()

	cases := []struct {
		name      string
		args      []string
		stdoutTTY bool
		disable   string
		want      bool
	}{
		{"terminal", []string{"version"}, true, "", true},
		{"stdout is not a terminal", []string{"version"}, false, "", false},
		{"json", []string{"version", "--json"}, true, "", false},
		{"jq filter", []string{"version", "--jq", ".version"}, true, "", false},
		{"quiet", []string{"version", "--quiet"}, true, "", false},
		{"notifier disabled", []string{"version"}, true, "LFED_NO_UPDATE_NOTIFIER", false},
		{"self-update disabled", []string{"version"}, true, selfupdate.NoSelfUpdateEnv, false},
		{"CI", []string{"version"}, true, "CI", false},
		{"update command", []string{"update", "--dry-run"}, true, "", false},
		// Help MUST work without network access.
		{"help command", []string{"help", "version"}, true, "", false},
		{"help topic", []string{"help", "exit-codes"}, true, "", false},
		{"command group", []string{"plugin"}, true, "", false},
		{"completion script", []string{"completion", "bash"}, true, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cache := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", cache)
			t.Setenv("HOME", cache)
			t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
			t.Setenv("LFED_NO_UPDATE_NOTIFIER", "")
			t.Setenv(selfupdate.NoSelfUpdateEnv, "")
			t.Setenv("CI", "")
			if tc.disable != "" {
				t.Setenv(tc.disable, "1")
			}
			f, out, errOut := newFactory()
			f.IOStreams.SetStdoutTTY(tc.stdoutTTY)
			f.IOStreams.SetStderrTTY(true)
			f.Executable = func() (string, error) { return "lfed", nil }
			f.Updater = &selfupdate.Client{HTTP: srv.Client(), APIBase: srv.URL}

			if err := Run(context.Background(), f, tc.args); err != nil {
				t.Fatal(err)
			}
			notice := "A new release of lfed is available: 0.1.0 → 0.2.0\nRun \"lfed update\" to install it.\n"
			if got := strings.Contains(errOut.String(), notice); got != tc.want {
				t.Errorf("notice printed = %v, want %v; stderr:\n%s", got, tc.want, errOut.String())
			}
			if strings.Contains(out.String(), "new release") {
				t.Errorf("notice on stdout:\n%s", out.String())
			}
		})
	}
}

func TestTerminalAuthStatusLeavesNoFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("LocalAppData", home)
	t.Setenv("LFED_STATE_DIR", filepath.Join(home, "state"))
	t.Setenv("LFED_PLUGIN_DIR", filepath.Join(home, "plugins"))
	t.Setenv("LFED_NO_UPDATE_NOTIFIER", "")
	t.Setenv(selfupdate.NoSelfUpdateEnv, "")
	t.Setenv("CI", "")
	keyring.MockInit()

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("auth status checked for updates")
	}))
	defer srv.Close()
	f, _, _ := newFactory()
	f.IOStreams.SetStdoutTTY(true)
	f.IOStreams.SetStderrTTY(true)
	f.Context = func() (contexts.Context, error) { return contexts.Lookup("staging") }
	f.Updater = &selfupdate.Client{HTTP: srv.Client(), APIBase: srv.URL}

	if err := Run(context.Background(), f, []string{"auth", "status"}); !errors.Is(err, authflow.ErrNotLoggedIn) {
		t.Fatalf("auth status: %v", err)
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("auth status created files or directories: %v", entries)
	}
}
