package pluginmgr

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInspectCredentialReportsShadowedSources(t *testing.T) {
	ctx := context.Background()
	// An empty PATH hides a "gh" on the test host.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GITHUB_TOKEN", "github_pat_fine")
	t.Setenv("GH_TOKEN", "classic")

	setDockerConfig(t, defaultRegistryHost)
	got := InspectCredential(ctx, defaultRegistryHost)
	if got.Sent != CredentialDocker || got.FineGrained || got.Err != nil ||
		!reflect.DeepEqual(got.Shadowed, []CredentialSource{CredentialGitHubToken, CredentialGHToken}) {
		t.Errorf("with a Docker credential: %+v", got)
	}

	setDockerConfig(t)
	got = InspectCredential(ctx, defaultRegistryHost)
	if got.Sent != CredentialGitHubToken || !got.FineGrained || !reflect.DeepEqual(got.Shadowed, []CredentialSource{CredentialGHToken}) {
		t.Errorf("without a Docker credential: %+v", got)
	}

	if got := InspectCredential(ctx, "registry.example.com"); got.Sent != CredentialNone || got.Shadowed != nil || got.GitHub {
		t.Errorf("another registry: %+v, want no credential", got)
	}

	// lfed treats a Docker config that does not parse as empty.
	if err := os.WriteFile(filepath.Join(os.Getenv("DOCKER_CONFIG"), "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = InspectCredential(ctx, defaultRegistryHost)
	if got.Sent != CredentialGitHubToken || got.Err == nil {
		t.Errorf("with a broken Docker config: %+v, want GITHUB_TOKEN and an error", got)
	}
}

func TestInspectTokenScopes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			http.NotFound(w, r)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer classic":
			w.Header().Set("X-OAuth-Scopes", "repo, write:packages")
		case "Bearer narrow":
			w.Header().Set("X-OAuth-Scopes", "repo, gist")
		case "Bearer scopeless":
			w.Header().Set("X-OAuth-Scopes", "")
		case "Bearer app":
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	setDockerConfig(t)
	t.Setenv("GH_TOKEN", "")

	for _, c := range []struct {
		token           string
		rejected, known bool
		reads           bool
	}{
		{"classic", false, true, true},
		{"narrow", false, true, false},
		{"scopeless", false, true, false},
		{"app", false, false, false},
		{"revoked", true, false, false},
	} {
		t.Setenv("GITHUB_TOKEN", c.token)
		got, err := InspectTokenScopes(context.Background(), srv.Client(), srv.URL)
		if err != nil {
			t.Fatalf("%s: %v", c.token, err)
		}
		if got.Rejected != c.rejected || got.Known != c.known || got.ReadsPackages() != c.reads {
			t.Errorf("%s: %+v, want rejected=%v known=%v reads=%v", c.token, got, c.rejected, c.known, c.reads)
		}
	}
}

func TestInspectPluginsReportsWhatListLeavesOut(t *testing.T) {
	dir := setPluginDir(t)
	writeFake(t, dir, "good", "Good plugin")
	writeFake(t, dir, "nobinary", "Plugin without a binary")
	if err := os.Remove(filepath.Join(dir, "nobinary", BinaryName("nobinary"))); err != nil {
		t.Fatal(err)
	}
	writeFake(t, dir, "badrecord", "Plugin with a broken record")
	if err := os.WriteFile(filepath.Join(dir, "badrecord", ManifestFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}

	reports, err := InspectPlugins()
	if err != nil {
		t.Fatal(err)
	}
	failed := map[string]bool{}
	for _, r := range reports {
		failed[r.Name] = r.Err != nil
	}
	if want := map[string]bool{"good": false, "nobinary": true, "badrecord": true}; !reflect.DeepEqual(failed, want) {
		t.Errorf("failed = %v, want %v", failed, want)
	}
}

func TestInspectCatalogs(t *testing.T) {
	f, _ := testFactory(t)
	ctx := context.Background()

	t.Setenv("LFED_CATALOG", writeTestCatalog(t, "registry.example.com", "hello", "other"))
	got, err := InspectCatalogs(ctx, f, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Alias != DefaultCatalogAlias || got[0].Origin != "LFED_CATALOG" || !got[0].Fetched || got[0].Plugins != 2 || got[0].Registry != "" || got[0].Err != nil {
		t.Errorf("file catalog: %+v", got)
	}

	// With offline set, a registry catalog resolves and is not fetched.
	t.Setenv("LFED_CATALOG", "")
	got, err = InspectCatalogs(ctx, f, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Ref != DefaultCatalog || got[0].Origin != "built-in" || got[0].Fetched || got[0].Registry != defaultRegistryHost || got[0].Err != nil {
		t.Errorf("built-in catalog, offline: %+v", got)
	}
}

func TestProbeSourceFindsNewerRelease(t *testing.T) {
	setPluginDir(t)
	host := testRegistry(t)
	archive := tarGz(t, helloBin, "lfed-hello")
	publish(t, host, "hello", "0.0.1", ">=0.1.0 <1", []platform{hostPlatform}, archive)
	f, _ := testFactory(t)
	ctx := context.Background()
	p, err := Install(ctx, f, "hello", Options{AllowUnsigned: true})
	if err != nil {
		t.Fatal(err)
	}

	newest, upgrade, err := ProbeSource(ctx, p, f.Version)
	if err != nil || newest != "0.0.1" || upgrade {
		t.Errorf("installed release is the newest: %q upgrade=%v err=%v", newest, upgrade, err)
	}

	publish(t, host, "hello", "0.0.2", ">=0.1.0 <1", []platform{hostPlatform}, archive)
	publish(t, host, "hello", "0.0.3", ">=9", []platform{hostPlatform}, archive)
	newest, upgrade, err = ProbeSource(ctx, p, f.Version)
	if err != nil || newest != "0.0.2" || !upgrade {
		t.Errorf("after a release: %q upgrade=%v err=%v; want 0.0.2, the newest that supports this lfed", newest, upgrade, err)
	}

	p.Source.Pinned = true
	if _, upgrade, _ := ProbeSource(ctx, p, f.Version); upgrade {
		t.Error("a pinned plugin reports an upgrade")
	}
}
