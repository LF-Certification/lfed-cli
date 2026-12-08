package pluginmgr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"oras.land/oras-go/v2/registry"
	"oras.land/oras-go/v2/registry/remote/auth"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
)

// The functions in this file report state that the plugin commands hide.
// "lfed doctor" prints the reports.

// RegistryCredential reports the credential sources for one registry.
type RegistryCredential struct {
	Host string

	// GitHub is true when Host is ghcr.io. The GitHub token sources apply
	// to that registry only.
	GitHub bool

	// Sent is the source of the credential that lfed sends to Host.
	Sent CredentialSource

	// Shadowed lists the lower sources that also hold a credential. lfed
	// does not send them.
	Shadowed []CredentialSource

	// FineGrained is true when lfed sends a GitHub fine-grained personal
	// access token.
	FineGrained bool

	// Err is the failure of a source. lfed treats that source as empty.
	Err error
}

// InspectCredential reads every credential source for host.
func InspectCredential(ctx context.Context, host string) RegistryCredential {
	r := RegistryCredential{Host: host, GitHub: host == defaultRegistryHost}
	for _, source := range credentialOrder {
		c, err := lookupCredential(ctx, source, host)
		switch {
		case err != nil:
			r.Err = fmt.Errorf("read %s: %w", source.Label(), err)
		case c == auth.EmptyCredential:
		case r.Sent == CredentialNone:
			r.Sent = source
			r.FineGrained = fineGrained(host, c)
		default:
			r.Shadowed = append(r.Shadowed, source)
		}
	}
	return r
}

// TokenScopes is the answer of the GitHub API about one token.
type TokenScopes struct {
	// Rejected is true when GitHub answers 401. The token is expired,
	// revoked or malformed.
	Rejected bool

	// Known is true when GitHub lists the scopes. GitHub lists the scopes
	// of a classic token only.
	Known  bool
	Scopes []string
}

// ReadsPackages reports whether the scopes allow a pull from ghcr.io.
// GitHub reports write:packages without the read:packages that it includes.
func (t TokenScopes) ReadsPackages() bool {
	return slices.Contains(t.Scopes, "read:packages") || slices.Contains(t.Scopes, "write:packages")
}

// InspectTokenScopes asks the GitHub API at apiBase about the token that
// lfed sends to ghcr.io. The token goes to GitHub only.
func InspectTokenScopes(ctx context.Context, client *http.Client, apiBase string) (TokenScopes, error) {
	c, _ := resolveCredential(ctx, defaultRegistryHost)
	if c.Password == "" {
		return TokenScopes{}, fmt.Errorf("lfed holds no token for %s", defaultRegistryHost)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/user", nil)
	if err != nil {
		return TokenScopes{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.Password)
	resp, err := client.Do(req)
	if err != nil {
		return TokenScopes{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))

	t := TokenScopes{Rejected: resp.StatusCode == http.StatusUnauthorized}
	if values := resp.Header.Values("X-OAuth-Scopes"); len(values) > 0 {
		t.Known = true
		for s := range strings.SplitSeq(strings.Join(values, ","), ",") {
			if s = strings.TrimSpace(s); s != "" {
				t.Scopes = append(t.Scopes, s)
			}
		}
	}
	return t, nil
}

// CatalogReport is the state of one plugin catalog.
type CatalogReport struct {
	// Alias is the config.yaml catalogs key, or "default".
	Alias string

	Ref string

	// Origin names the setting that supplied Ref: "LFED_CATALOG",
	// "config.yaml" or "built-in".
	Origin string

	// Registry is the registry host of an OCI catalog. A file catalog has
	// none.
	Registry string

	// Fetched is true when lfed loaded the catalog and, for an OCI
	// catalog, verified its signature.
	Fetched bool
	Plugins int

	Err error
}

// InspectCatalogs resolves the default catalog and every catalog in
// config.yaml, then loads each one. With offline set, it loads file
// catalogs only.
func InspectCatalogs(ctx context.Context, f *cmdutil.Factory, offline bool) ([]CatalogReport, error) {
	aliases, err := catalogAliases(f)
	if err != nil {
		return nil, err
	}
	reports := make([]CatalogReport, 0, len(aliases))
	for _, alias := range aliases {
		r := CatalogReport{Alias: CatalogLabel(alias)}
		r.Ref, _, r.Origin, r.Err = catalogSource(f, Options{}, alias)
		if r.Err == nil {
			file := CatalogIsFile(r.Ref)
			if parsed, err := registry.ParseReference(r.Ref); err == nil && !file {
				r.Registry = parsed.Registry
			}
			if file || !offline {
				var c *Catalog
				if c, _, r.Err = loadCatalog(ctx, f, Options{}, alias); r.Err == nil {
					r.Fetched, r.Plugins = true, len(c.Plugins)
				}
			}
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// PluginReport is the state of one directory under the plugin directory.
type PluginReport struct {
	Name   string
	Plugin Installed

	// Err states why lfed cannot run the plugin: the record does not
	// load, or the binary is missing or not executable.
	Err error
}

// InspectPlugins reports every plugin directory. List leaves out a
// directory whose record does not load.
func InspectPlugins() ([]PluginReport, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read plugin dir: %w", err)
	}
	var reports []PluginReport
	for _, e := range entries {
		if !e.IsDir() || !nameRe.MatchString(e.Name()) {
			continue
		}
		p, err := load(dir, e.Name())
		if err == nil {
			err = checkBinary(p.Binary)
		}
		reports = append(reports, PluginReport{Name: e.Name(), Plugin: p, Err: err})
	}
	return reports, nil
}

func checkBinary(bin string) error {
	info, err := os.Stat(bin)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s is missing", bin)
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file", bin)
	case runtime.GOOS != "windows" && info.Mode()&0o111 == 0:
		return fmt.Errorf("%s is not executable", bin)
	}
	return nil
}

// ProbeSource asks the registry that holds p for the newest release that
// supports the running lfed. upgrade is true when "lfed plugin upgrade"
// installs that release.
func ProbeSource(ctx context.Context, p Installed, running string) (newest string, upgrade bool, err error) {
	src := Source{Type: SourceOCI, Ref: p.Source.Ref}
	repo, err := ociRepository(src)
	if err != nil {
		return "", false, err
	}
	res, err := resolveOCI(ctx, repo, src, running)
	if err != nil {
		return "", false, err
	}
	return res.Version, !p.Source.Pinned && newer(res.Version, p.Source.Version), nil
}
