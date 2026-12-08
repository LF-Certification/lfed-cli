package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

func TestDryRunJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name": "v0.2.0"}`)
	}))
	defer srv.Close()
	ios, _, out, _ := iostreams.Test()
	f := &cmdutil.Factory{
		IOStreams:  ios,
		Version:    "0.1.0",
		JSON:       true,
		Executable: func() (string, error) { return "lfed", nil },
		Updater:    &selfupdate.Client{HTTP: srv.Client(), APIBase: srv.URL},
	}
	cmd := NewCmd(f)
	cmd.SetArgs([]string{"--dry-run"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"from\": \"0.1.0\",\n  \"to\": \"0.2.0\",\n  \"updated\": false,\n  \"note\": \"dry run\"\n}\n"
	if out.String() != want {
		t.Errorf("output = %s, want %s", out.String(), want)
	}
}

// The release is the positional argument: no request for the newest
// release leaves the host.
func TestVersionArgumentSelectsTheRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("lfed asked for the newest release")
	}))
	defer srv.Close()
	ios, _, out, _ := iostreams.Test()
	f := &cmdutil.Factory{
		IOStreams:  ios,
		Version:    "0.3.0",
		Executable: func() (string, error) { return "lfed", nil },
		Updater:    &selfupdate.Client{HTTP: srv.Client(), APIBase: srv.URL},
	}
	cmd := NewCmd(f)
	cmd.SetArgs([]string{"0.2.0", "--dry-run"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := "FROM\t0.3.0\nTO\t0.2.0\nRESULT\tdry run\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}
