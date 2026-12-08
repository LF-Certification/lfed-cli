package pluginmgr

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/errcode"
)

// setDockerConfig points DOCKER_CONFIG at a config that holds one
// credential for each host.
func setDockerConfig(t *testing.T, hosts ...string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	var auths []string
	for _, h := range hosts {
		auths = append(auths, `"`+h+`":{"auth":"`+base64.StdEncoding.EncodeToString([]byte("user:docker-secret"))+`"}`)
	}
	data := `{"auths":{` + strings.Join(auths, ",") + `}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialScopesGitHubTokenToDefaultRegistry(t *testing.T) {
	setDockerConfig(t)
	t.Setenv("GITHUB_TOKEN", "gh-secret")
	t.Setenv("GH_TOKEN", "")
	ctx := context.Background()

	for _, host := range []string{"registry.example.com", "127.0.0.1:5000", "localhost:5000", "ghcr.io.example.com"} {
		if got, source := resolveCredential(ctx, host); got != auth.EmptyCredential || source != CredentialNone {
			t.Errorf("resolveCredential(%q) = %+v from %q, want anonymous", host, got, source)
		}
	}

	got, source := resolveCredential(ctx, defaultRegistryHost)
	if got.Password != "gh-secret" || source != CredentialGitHubToken {
		t.Errorf("resolveCredential(%q) = %+v from %q, want the GITHUB_TOKEN", defaultRegistryHost, got, source)
	}
}

func TestCredentialPrecedence(t *testing.T) {
	ctx := context.Background()
	t.Setenv("GITHUB_TOKEN", "github-token")
	t.Setenv("GH_TOKEN", "gh-token")

	setDockerConfig(t, defaultRegistryHost)
	if got, source := resolveCredential(ctx, defaultRegistryHost); got.Password != "docker-secret" || source != CredentialDocker {
		t.Errorf("with a Docker credential: %+v from %q, want the Docker config", got, source)
	}

	setDockerConfig(t)
	if got, source := resolveCredential(ctx, defaultRegistryHost); got.Password != "github-token" || source != CredentialGitHubToken {
		t.Errorf("with both variables: %+v from %q, want GITHUB_TOKEN", got, source)
	}

	t.Setenv("GITHUB_TOKEN", "")
	if got, source := resolveCredential(ctx, defaultRegistryHost); got.Password != "gh-token" || source != CredentialGHToken {
		t.Errorf("with GH_TOKEN: %+v from %q, want GH_TOKEN", got, source)
	}
}

func TestDeniedErrorNamesTheCredentialSent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	fetch := func() string {
		repo, err := ociRepository(Source{Ref: host + "/acme/foo"})
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = fetchIndex(context.Background(), repo, "1.0.0")
		if err == nil {
			t.Fatal("fetchIndex succeeded against a registry that denies every request")
		}
		return err.Error()
	}

	setDockerConfig(t)
	want := host + " denied access to " + host + `/acme/foo:1.0.0; lfed sent no credential; run "docker login ` + host + `"`
	if got := fetch(); got != want {
		t.Errorf("no credential:\n got %s\nwant %s", got, want)
	}

	setDockerConfig(t, host)
	want = host + " denied access to " + host + `/acme/foo:1.0.0 with the credential from the Docker config; run "docker login ` + host + `" again`
	if got := fetch(); got != want {
		t.Errorf("Docker credential:\n got %s\nwant %s", got, want)
	}
}

func TestDeniedErrorReportsAFineGrainedToken(t *testing.T) {
	setDockerConfig(t)
	t.Setenv("GITHUB_TOKEN", "github_pat_fine")
	repo, err := ociRepository(Source{Ref: defaultRegistryHost + "/acme/foo"})
	if err != nil {
		t.Fatal(err)
	}
	// The registry asks for the credential before it denies the request.
	if _, err := repo.Client.(*registryClient).Credential(context.Background(), defaultRegistryHost); err != nil {
		t.Fatal(err)
	}
	err = ociError(repo, defaultRegistryHost+"/acme/foo:1.0.0", &errcode.ErrorResponse{StatusCode: http.StatusForbidden})

	var denied *DeniedError
	if !errors.As(err, &denied) || !denied.FineGrained || denied.Sent != CredentialGitHubToken || denied.Status != http.StatusForbidden {
		t.Fatalf("err = %#v, want a DeniedError for a fine-grained GITHUB_TOKEN", err)
	}
	if want := "set GITHUB_TOKEN to a classic token that has the read:packages scope"; denied.Fix() != want {
		t.Errorf("Fix() = %q, want %q", denied.Fix(), want)
	}
}
