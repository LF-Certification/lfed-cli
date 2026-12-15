package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/config"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/internal/selfupdate"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

type fixture struct {
	f         *cmdutil.Factory
	out       *bytes.Buffer
	pluginDir string
}

// newFixture isolates every path and credential source that the checks
// read. The empty PATH hides an lfed and a gh on the test host.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	keyring.MockInit()
	home := t.TempDir()
	fx := &fixture{pluginDir: filepath.Join(home, "plugins")}
	for k, v := range map[string]string{
		"HOME":            home,
		"XDG_CACHE_HOME":  filepath.Join(home, "cache"),
		"PATH":            filepath.Join(home, "bin"),
		"LFED_CONFIG_DIR": filepath.Join(home, "config"),
		"LFED_STATE_DIR":  filepath.Join(home, "state"),
		"LFED_PLUGIN_DIR": fx.pluginDir,
		"DOCKER_CONFIG":   filepath.Join(home, "docker"),
		"LFED_CATALOG":    "",
		"LFED_CONTEXT":    "",
		"GITHUB_TOKEN":    "",
		"GH_TOKEN":        "",
	} {
		t.Setenv(k, v)
	}
	ios, _, out, _ := iostreams.Test()
	fx.out = out
	fx.f = &cmdutil.Factory{
		IOStreams:  ios,
		Version:    "0.3.0",
		JSON:       true,
		Config:     config.Load,
		Context:    func() (contexts.Context, error) { return contexts.Context{}, contexts.ErrNoContext },
		Executable: func() (string, error) { return "/opt/lfed", nil },
	}
	return fx
}

// run returns the checks by name and the error of the command.
func (fx *fixture) run(t *testing.T, args ...string) (map[string]check, error) {
	t.Helper()
	cmd := NewCmd(fx.f)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs(args)
	runErr := cmd.ExecuteContext(context.Background())
	var checks []check
	if err := json.Unmarshal(fx.out.Bytes(), &checks); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, fx.out)
	}
	byName := map[string]check{}
	for _, c := range checks {
		byName[c.Name] = c
	}
	return byName, runErr
}

func (fx *fixture) writePlugin(t *testing.T, name, record string) {
	t.Helper()
	dir := filepath.Join(fx.pluginDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginmgr.BinaryName(name)), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginmgr.ManifestFile), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
}

func record(name, requires, source string) string {
	return fmt.Sprintf(`{"schema_version":"1","name":%q,"version":"1.0.0","summary":"Test","requires_lfed":%q,"source":%s}`, name, requires, source)
}

func TestOfflineReportsBrokenPlugins(t *testing.T) {
	fx := newFixture(t)
	fx.writePlugin(t, "good", record("good", ">=0.1.0", `{"type":"path","path":"/src/lfed-good"}`))
	fx.writePlugin(t, "future", record("future", ">=9", `{"type":"path","path":"/src/lfed-future"}`))
	fx.writePlugin(t, "orphan", record("orphan", ">=0.1.0", `{"type":"catalog","ref":"registry.example.com/acme/orphan","catalog":"acme","version":"1.0.0"}`))
	fx.writePlugin(t, "broken", "{")

	checks, err := fx.run(t, "--offline")
	if err == nil || err.Error() != fmt.Sprintf("2 of %d checks failed", len(checks)) {
		t.Errorf("err = %v, want 2 failed checks of %d", err, len(checks))
	}
	for name, want := range map[string]status{
		"plugin good":                   statusOK,
		"plugin future":                 statusFail,
		"plugin orphan":                 statusWarn,
		"plugin broken":                 statusFail,
		"release":                       statusSkip,
		"catalog default":               statusSkip,
		"context":                       statusWarn,
		"login":                         statusSkip,
		"registry ghcr.io":              statusOK,
		"registry registry.example.com": statusOK,
	} {
		if got := checks[name]; got.Status != want {
			t.Errorf("%s: status %q, want %q (%+v)", name, got.Status, want, got)
		}
	}
	if got := checks["plugin future"]; got.Fix != `run "lfed plugin upgrade future" or "lfed update"` {
		t.Errorf("plugin future: fix = %q", got.Fix)
	}
	if got := checks["plugin orphan"]; got.Fix != `run "lfed plugin catalog add acme <ref>"` {
		t.Errorf("plugin orphan: fix = %q", got.Fix)
	}
}

func TestDeniedCatalogNamesTheCredentialAndTheFix(t *testing.T) {
	fx := newFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			fmt.Fprint(w, `{"tag_name": "v0.4.0"}`)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	fx.f.Updater = &selfupdate.Client{HTTP: srv.Client(), APIBase: srv.URL}
	t.Setenv("LFED_CATALOG", host+"/acme/catalog:latest")

	checks, err := fx.run(t)
	if err == nil || !strings.HasPrefix(err.Error(), "1 of ") {
		t.Errorf("err = %v, want 1 failed check", err)
	}
	want := check{
		Name:   "catalog default",
		Status: statusFail,
		Detail: host + "/acme/catalog:latest (from LFED_CATALOG); HTTP 401; lfed sent no credential",
		Fix:    `run "docker login ` + host + `"`,
	}
	if got := checks["catalog default"]; got != want {
		t.Errorf("catalog default:\n got %+v\nwant %+v", got, want)
	}
	if got := checks["registry "+host]; got.Status != statusOK || got.Detail != "lfed sends no credential" {
		t.Errorf("registry: %+v", got)
	}
	if got := checks["release"]; got.Status != statusWarn || got.Detail != "0.4.0 is available" || got.Fix != `run "lfed update"` {
		t.Errorf("release: %+v", got)
	}
}

func TestTokenCheck(t *testing.T) {
	gh := pluginmgr.RegistryCredential{Host: "ghcr.io", GitHub: true, Sent: pluginmgr.CredentialGH}
	fineGrained := gh
	fineGrained.FineGrained = true
	classic := pluginmgr.TokenScopes{Known: true, Scopes: []string{"repo", "read:packages"}}
	narrow := pluginmgr.TokenScopes{Known: true, Scopes: []string{"repo"}}

	for _, c := range []struct {
		name    string
		cred    pluginmgr.RegistryCredential
		scopes  pluginmgr.TokenScopes
		offline bool
		want    status
		fix     string
	}{
		{"classic token with the scope", gh, classic, false, statusOK, ""},
		{"classic token without the scope", gh, narrow, false, statusWarn, `run "gh auth refresh -s read:packages"`},
		{"token type without scopes", gh, pluginmgr.TokenScopes{}, false, statusOK, ""},
		{"offline", gh, pluginmgr.TokenScopes{}, true, statusSkip, ""},
		{"fine-grained token, offline", fineGrained, pluginmgr.TokenScopes{}, true, statusWarn, `run "gh auth login -s read:packages" and log in with the web browser`},
		{"rejected fine-grained token", fineGrained, pluginmgr.TokenScopes{Rejected: true}, false, statusFail, `run "gh auth login -s read:packages" and log in with the web browser`},
	} {
		if got := tokenCheck(c.cred, c.scopes, c.offline); got.Status != c.want || got.Fix != c.fix {
			t.Errorf("%s: %+v, want status %q and fix %q", c.name, got, c.want, c.fix)
		}
	}
}

func TestTableHasNoTokenValueAndPutsTheFixOnItsOwnLine(t *testing.T) {
	fx := newFixture(t)
	fx.f.JSON = false
	fx.f.IOStreams.SetStdoutTTY(true)
	t.Setenv("GITHUB_TOKEN", "github_pat_secret")
	cmd := NewCmd(fx.f)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs([]string{"--offline"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := fx.out.String()
	if strings.Contains(out, "github_pat_secret") {
		t.Errorf("the output holds the token:\n%s", out)
	}
	var fix string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "token ghcr.io") {
			fix = "next"
		} else if fix == "next" {
			fix = strings.TrimSpace(line)
		}
	}
	if want := "fix: set GITHUB_TOKEN to a classic token that has the read:packages scope"; fix != want {
		t.Errorf("line after the token check = %q, want %q\n%s", fix, want, out)
	}
}

// A pipe gets one check on each line. The fix is the fourth field.
func TestPipedOutputPutsTheFixInTheFourthField(t *testing.T) {
	fx := newFixture(t)
	fx.f.JSON = false
	t.Setenv("GITHUB_TOKEN", "github_pat_secret")
	cmd := NewCmd(fx.f)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs([]string{"--offline"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	var token []string
	for line := range strings.SplitSeq(strings.TrimSuffix(fx.out.String(), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("line has %d fields, want 4: %q", len(fields), line)
		}
		if fields[0] == "token ghcr.io" {
			token = fields
		}
	}
	if want := "set GITHUB_TOKEN to a classic token that has the read:packages scope"; token == nil || token[1] != "warn" || token[3] != want {
		t.Errorf("token check = %q, want status warn and fix %q", token, want)
	}
}

func TestOfflineWarnsAboutMissingPrerequisites(t *testing.T) {
	fx := newFixture(t)
	present := filepath.Join(os.Getenv("PATH"), "present")
	if err := os.MkdirAll(filepath.Dir(present), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(present, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fx.writePlugin(t, "needy", `{"schema_version":"1","name":"needy","version":"1.0.0","summary":"Test","requires_lfed":">=0.1.0",
	  "prerequisites":[{"binary":"present"},{"binary":"absent","why":"renders output","install":"brew install absent"}],
	  "source":{"type":"path","path":"/src/lfed-needy"}}`)

	checks, _ := fx.run(t, "--offline")
	if got := checks["plugin needy"]; got.Status != statusOK {
		t.Errorf("plugin needy: %+v", got)
	}
	got := checks["plugin needy prerequisite absent"]
	if got.Status != statusWarn || got.Detail != "absent is not on PATH; renders output" || got.Fix != "brew install absent" {
		t.Errorf("prerequisite absent = %+v", got)
	}
	if got, ok := checks["plugin needy prerequisite present"]; ok {
		t.Errorf("present prerequisite reported: %+v", got)
	}
}
