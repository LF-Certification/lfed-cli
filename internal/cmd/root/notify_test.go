package root

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
		{"structured output", []string{"version", "-o", "yaml"}, true, "", false},
		{"jq filter", []string{"version", "--jq", ".version"}, true, "", false},
		{"disabled", []string{"version"}, true, "1", false},
		{"update command", []string{"update", "--dry-run"}, true, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cache := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", cache)
			t.Setenv("HOME", cache)
			t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
			t.Setenv("LFED_NO_UPDATE_NOTIFIER", tc.disable)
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
