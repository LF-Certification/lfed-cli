package pluginmgr

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
)

// defaultRegistryHost is the registry that GITHUB_TOKEN, GH_TOKEN and
// "gh auth token" are valid for. Other hosts use the Docker config only.
const defaultRegistryHost = "ghcr.io"

// fineGrainedPrefix starts a GitHub fine-grained personal access token.
// GitHub Packages accepts classic tokens only.
const fineGrainedPrefix = "github_pat_"

// fineGrained reports whether c is a fine-grained personal access token
// for ghcr.io.
func fineGrained(hostport string, c auth.Credential) bool {
	return hostport == defaultRegistryHost && strings.HasPrefix(c.Password, fineGrainedPrefix)
}

// ClassicTokenFix names the action that puts a classic token with the
// read:packages scope in source.
func ClassicTokenFix(source CredentialSource, host string) string {
	switch source {
	case CredentialDocker:
		return fmt.Sprintf(`run "docker login %s" with a classic token that has the read:packages scope`, host)
	case CredentialGH:
		return `run "gh auth login -s read:packages" and log in with the web browser`
	}
	return fmt.Sprintf("set %s to a classic token that has the read:packages scope", source.Label())
}

// CredentialSource names the place that holds a registry credential.
type CredentialSource string

// #nosec G101 -- enum labels for credential sources, not hardcoded secrets
const (
	CredentialNone        CredentialSource = ""
	CredentialDocker      CredentialSource = "docker-config"
	CredentialGitHubToken CredentialSource = "GITHUB_TOKEN"
	CredentialGHToken     CredentialSource = "GH_TOKEN"
	CredentialGH          CredentialSource = "gh"
)

// credentialOrder is the precedence of the credential sources. lfed sends
// the credential of the first source that holds one. A registry that
// rejects it does not make lfed try the next source.
var credentialOrder = []CredentialSource{CredentialDocker, CredentialGitHubToken, CredentialGHToken, CredentialGH}

// Label names the place that holds the credential.
func (s CredentialSource) Label() string {
	switch s {
	case CredentialDocker:
		return "the Docker config"
	case CredentialGH:
		return `"gh auth token"`
	}
	return string(s)
}

// String names the credential in a message.
func (s CredentialSource) String() string {
	switch s {
	case CredentialNone:
		return "no credential"
	case CredentialDocker:
		return "the credential from " + s.Label()
	}
	return "the token from " + s.Label()
}

// resolveCredential returns the credential that lfed sends to hostport and
// the source that holds it. A source that fails counts as empty.
func resolveCredential(ctx context.Context, hostport string) (auth.Credential, CredentialSource) {
	for _, src := range credentialOrder {
		if c, err := lookupCredential(ctx, src, hostport); err == nil && c != auth.EmptyCredential {
			return c, src
		}
	}
	return auth.EmptyCredential, CredentialNone
}

// lookupCredential returns the credential that src holds for hostport, or
// auth.EmptyCredential when it holds none.
func lookupCredential(ctx context.Context, src CredentialSource, hostport string) (auth.Credential, error) {
	if src == CredentialDocker {
		store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
		if err != nil {
			return auth.EmptyCredential, err
		}
		return store.Get(ctx, hostport)
	}
	if hostport != defaultRegistryHost {
		return auth.EmptyCredential, nil
	}
	var tok string
	switch src {
	case CredentialGitHubToken, CredentialGHToken:
		tok = os.Getenv(string(src))
	case CredentialGH:
		tok = ghToken(ctx)
	}
	if tok == "" {
		return auth.EmptyCredential, nil
	}
	return auth.Credential{Username: "x-access-token", Password: tok}, nil
}

func ghToken(ctx context.Context) string {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	// #nosec G204 -- invokes gh resolved via LookPath with fixed args
	out, err := exec.CommandContext(ctx, gh, "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
