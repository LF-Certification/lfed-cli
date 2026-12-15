// Package doctor implements "lfed doctor".
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/internal/authflow"
	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/config"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/credstore"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
	sdkplugin "go.ed.linuxfoundation.org/lfed/sdk/plugin"
	"go.ed.linuxfoundation.org/lfed/sdk/usage"
)

type status string

const (
	statusOK   status = "ok"
	statusWarn status = "warn"
	statusFail status = "fail"
	statusSkip status = "skip"
)

type check struct {
	Name   string `json:"check"`
	Status status `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

const loginFix = `run "lfed auth login"`

func NewCmd(f *cmdutil.Factory) *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the lfed installation and report problems",
		Long: cmdutil.Long(`
			Check the lfed installation and print one line for each check.

			lfed checks the binary, its directories, the variables that change
			its behaviour, the login for the active context, the credential
			for each plugin registry, each plugin catalog and each installed
			plugin.

			The status of a check is "ok", "warn", "fail" or "skip". A check
			that a command repairs has a fix. On a terminal the fix is a
			"fix:" line under the check. In a pipe it is the fourth field of
			the line. With --json it is the key "fix". The command exits 1
			when a check has the status "fail".

			lfed contacts GitHub, the plugin registries and the login service.
			--offline skips the checks that need them. lfed never prints a
			token.
		`),
		Example: cmdutil.Examples(`
			# Check the installation
			$ lfed doctor

			# Check without network access
			$ lfed doctor --offline

			# List the failed checks
			$ lfed doctor --jq '.[] | select(.status == "fail")'
		`),
		Args: usage.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p := f.Printer()
			d := &doctor{f: f, offline: offline}
			stop := f.StartProgress("Checking lfed")
			d.run(cmd.Context())
			stop()
			rows := d.checks
			columns := []output.Column[check]{
				{Header: "check", Value: func(c check) string { return c.Name }},
				{Header: "status", Value: func(c check) string { return string(c.Status) }},
				{Header: "detail", Value: func(c check) string { return c.Detail }},
			}
			switch {
			case p.Mode.Structured():
			case p.TTY:
				rows = tableRows(rows)
			default:
				columns = append(columns, output.Column[check]{Header: "fix", Value: func(c check) string { return c.Fix }})
			}
			if err := output.Print(p, rows, columns); err != nil {
				return err
			}
			failed := 0
			for _, c := range d.checks {
				if c.Status == statusFail {
					failed++
				}
			}
			if failed > 0 {
				return fmt.Errorf("%d of %d checks failed", failed, len(d.checks))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "Skip the checks that need network access.")
	return cmd
}

type doctor struct {
	f       *cmdutil.Factory
	offline bool
	checks  []check
}

func (d *doctor) add(name string, s status, detail, fix string) {
	d.checks = append(d.checks, check{Name: name, Status: s, Detail: detail, Fix: fix})
}

func (d *doctor) run(ctx context.Context) {
	d.binary(ctx)
	d.directories()
	d.environment()
	d.login(ctx)
	d.plugins(ctx)
}

// tableRows puts the fix of a check on a line of its own under the
// detail. A FIX column after the detail does not fit a terminal. A pipe
// gets the fix as a field, so each line stays one check.
func tableRows(checks []check) []check {
	rows := make([]check, 0, len(checks))
	for _, c := range checks {
		fix := c.Fix
		c.Fix = ""
		rows = append(rows, c)
		if fix != "" {
			rows = append(rows, check{Detail: "fix: " + fix})
		}
	}
	return rows
}

func (d *doctor) binary(ctx context.Context) {
	detail := fmt.Sprintf("%s for %s/%s", d.f.Version, runtime.GOOS, runtime.GOARCH)
	exe, err := d.f.Executable()
	if err != nil {
		d.add("lfed", statusWarn, detail+"; the path of the binary is unknown: "+err.Error(), "")
	} else if onPath, err := exec.LookPath("lfed"); err == nil && differentFiles(onPath, exe) {
		d.add("lfed", statusWarn, fmt.Sprintf(`%s at %s; PATH resolves "lfed" to %s`, detail, exe, onPath),
			"remove the binary that you do not use, or change PATH")
	} else {
		d.add("lfed", statusOK, detail+" at "+exe, "")
	}

	if d.offline {
		d.add("release", statusSkip, "--offline", "")
		return
	}
	latest, err := d.f.Updater.Latest(ctx)
	running, parseErr := semver.StrictNewVersion(d.f.Version)
	switch {
	case err != nil:
		d.add("release", statusWarn, err.Error(), "")
	case parseErr != nil || running.Prerelease() != "":
		d.add("release", statusOK, fmt.Sprintf("the newest release is %s; this lfed is not a release build", latest), "")
	case latest.GreaterThan(running):
		d.add("release", statusWarn, fmt.Sprintf("%s is available", latest), `run "lfed update"`)
	default:
		d.add("release", statusOK, fmt.Sprintf("the newest release is %s", latest), "")
	}
}

// differentFiles reports whether a and b both exist and are not one file.
func differentFiles(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && !os.SameFile(ai, bi)
}

func cacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "lfed"), nil
}

func (d *doctor) directories() {
	for _, dir := range []struct {
		name     string
		path     func() (string, error)
		variable string
		// onFail is statusWarn for a directory that lfed can work without.
		onFail status
	}{
		{"config dir", config.Dir, "LFED_CONFIG_DIR", statusFail},
		{"state dir", credstore.Dir, "LFED_STATE_DIR", statusFail},
		{"plugin dir", pluginmgr.Dir, "LFED_PLUGIN_DIR", statusFail},
		{"cache dir", cacheDir, "XDG_CACHE_HOME", statusWarn},
	} {
		path, err := dir.path()
		if err != nil {
			d.add(dir.name, statusFail, err.Error(), "")
			continue
		}
		exists, err := writable(path)
		switch {
		case err != nil:
			d.add(dir.name, dir.onFail, fmt.Sprintf("lfed cannot write to %s: %v", path, err),
				fmt.Sprintf("make the directory writable, or set %s to another directory", dir.variable))
		case !exists:
			d.add(dir.name, statusOK, path+" (lfed creates it on first use)", "")
		default:
			d.add(dir.name, statusOK, path, "")
		}
	}
}

// writable reports whether lfed can create a file in dir. When dir does
// not exist, it tests the nearest parent that does: lfed creates dir there.
func writable(dir string) (exists bool, err error) {
	probe := dir
	for {
		info, statErr := os.Stat(probe)
		if statErr == nil {
			if !info.IsDir() {
				return false, fmt.Errorf("%s is not a directory", probe)
			}
			break
		}
		parent := filepath.Dir(probe)
		if !errors.Is(statErr, fs.ErrNotExist) || parent == probe {
			return false, statErr
		}
		probe = parent
	}
	f, err := os.CreateTemp(probe, ".lfed-doctor-*")
	if err != nil {
		return probe == dir, err
	}
	_ = f.Close()
	return probe == dir, os.Remove(f.Name())
}

// environment lists the variables that are set and change what lfed does.
func (d *doctor) environment() {
	for _, name := range []string{
		"LFED_CONTEXT", "LFED_CONFIG_DIR", "LFED_STATE_DIR", "LFED_PLUGIN_DIR", "LFED_CATALOG",
		"LFED_DEBUG", "LFED_NO_UPDATE_NOTIFIER", "LFED_NO_SELF_UPDATE", "DOCKER_CONFIG", "GITHUB_TOKEN", "GH_TOKEN",
		"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy",
	} {
		value := os.Getenv(name)
		switch {
		case value == "":
			continue
		case name == "GITHUB_TOKEN" || name == "GH_TOKEN":
			value = "set; lfed does not print the value"
		case strings.HasSuffix(strings.ToLower(name), "_proxy"):
			// A proxy URL can carry a password.
			if u, err := url.Parse(value); err == nil && u.User != nil {
				value = u.Redacted()
			}
		}
		d.add("env "+name, statusOK, value, "")
	}
}

func (d *doctor) login(ctx context.Context) {
	path, err := config.Path()
	if err != nil {
		d.add("config", statusFail, err.Error(), "")
	} else if _, err := d.f.Config(); err != nil {
		d.add("config", statusFail, err.Error(), "correct or remove "+path)
	} else if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		d.add("config", statusOK, path+" does not exist; the defaults apply", "")
	} else {
		d.add("config", statusOK, path, "")
	}

	if err := credstore.ProbeKeyring(); err != nil {
		d.add("keychain", statusWarn,
			fmt.Sprintf("the system keychain does not answer: %v; lfed reads the credentials from a file in the state dir", err),
			`on a host without a keychain, run "lfed auth login --insecure-storage"`)
	} else {
		d.add("keychain", statusOK, "the system keychain answers", "")
	}

	c, err := d.f.Context()
	switch {
	case errors.Is(err, contexts.ErrNoContext):
		d.add("context", statusWarn, "no context is set", `run "lfed context use <dev|staging|prod>"`)
		d.add("login", statusSkip, "no context is set", "")
		return
	case err != nil:
		d.add("context", statusFail, err.Error(), "")
		d.add("login", statusSkip, "the context does not resolve", "")
		return
	}
	origin := "config.yaml"
	if d.f.ContextFlag != "" {
		origin = "--context"
	} else if os.Getenv("LFED_CONTEXT") != "" {
		origin = "LFED_CONTEXT"
	}
	d.add("context", statusOK, fmt.Sprintf("%s (from %s); API %s", c.Name, origin, c.APIBaseURL()), "")

	store, err := credstore.New(credstore.Options{Context: string(c.Name)})
	if err != nil {
		d.add("login", statusFail, err.Error(), "")
		return
	}
	creds, backend, err := store.LoadCredentials()
	switch {
	case errors.Is(err, credstore.ErrNotFound):
		d.add("login", statusWarn, fmt.Sprintf("not logged in to %s", c.Name), loginFix)
		return
	case err != nil:
		d.add("login", statusFail, err.Error(), loginFix)
		return
	}
	token := creds.AccessToken
	if !d.offline {
		token, err = authflow.Token(ctx, c, store)
		switch {
		case errors.Is(err, authflow.ErrSessionExpired):
			d.add("login", statusFail, fmt.Sprintf("the session for %s is expired or revoked", c.Name), loginFix)
			return
		case errors.Is(err, authflow.ErrNoRefreshToken):
			d.add("login", statusFail, "the access token is expired and lfed holds no refresh token", loginFix)
			return
		case err != nil:
			d.add("login", statusFail, err.Error(), "")
			return
		}
	} else if !creds.ValidAccessToken() {
		d.add("login", statusOK, fmt.Sprintf("the access token is expired; lfed refreshes it on the next command; storage: %s", backend), "")
		return
	}
	claims, err := authflow.DecodeClaims(token)
	if err != nil {
		d.add("login", statusFail, "the access token does not decode: "+err.Error(), loginFix)
		return
	}
	d.add("login", statusOK, fmt.Sprintf("%s; the access token expires %s; storage: %s",
		claims.Username, claims.Expiry.Local().Format(time.RFC3339), backend), "")
}

func (d *doctor) plugins(ctx context.Context) {
	hosts := map[string]bool{}
	catalogs, err := pluginmgr.InspectCatalogs(ctx, d.f, d.offline)
	if err != nil {
		d.add("catalogs", statusFail, err.Error(), "")
	}
	// aliases stays nil when the config does not load: the plugin check
	// then cannot tell which catalogs exist.
	var aliases map[string]bool
	for _, c := range catalogs {
		if aliases == nil {
			aliases = map[string]bool{}
		}
		aliases[c.Alias] = true
		if c.Registry != "" {
			hosts[c.Registry] = true
		}
	}
	plugins, err := pluginmgr.InspectPlugins()
	if err != nil {
		d.add("plugins", statusFail, err.Error(), "")
	}
	for _, p := range plugins {
		if host, _, ok := strings.Cut(p.Plugin.Source.Ref, "/"); ok && fromRegistry(p.Plugin.Source) {
			hosts[host] = true
		}
	}

	for _, host := range slices.Sorted(maps.Keys(hosts)) {
		d.registry(ctx, host)
	}
	for _, c := range catalogs {
		d.catalog(c)
	}
	for _, p := range plugins {
		d.plugin(ctx, p, aliases)
		if p.Err == nil {
			d.prerequisites(p.Name, p.Plugin.Manifest.Prerequisites)
		}
	}
}

func fromRegistry(s pluginmgr.Source) bool {
	return s.Type == pluginmgr.SourceOCI || s.Type == pluginmgr.SourceCatalog
}

func (d *doctor) registry(ctx context.Context, host string) {
	cred := pluginmgr.InspectCredential(ctx, host)
	detail := "lfed sends " + cred.Sent.String()
	if len(cred.Shadowed) > 0 {
		labels := make([]string, len(cred.Shadowed))
		for i, s := range cred.Shadowed {
			labels[i] = s.Label()
		}
		detail += "; not sent: " + strings.Join(labels, ", ")
	}
	if cred.Err != nil {
		d.add("registry "+host, statusWarn, detail+"; "+cred.Err.Error(), "correct the Docker config")
	} else {
		d.add("registry "+host, statusOK, detail, "")
	}
	if cred.GitHub && cred.Sent != pluginmgr.CredentialNone {
		d.token(ctx, cred)
	}
}

// token checks the GitHub token that lfed sends to ghcr.io. ghcr.io
// answers 403 for a bad token and for a missing permission alike. The
// GitHub API tells them apart.
func (d *doctor) token(ctx context.Context, cred pluginmgr.RegistryCredential) {
	var scopes pluginmgr.TokenScopes
	if !d.offline {
		var err error
		if scopes, err = pluginmgr.InspectTokenScopes(ctx, d.f.Updater.HTTP, d.f.Updater.APIBase); err != nil {
			d.add("token "+cred.Host, statusWarn, "GitHub did not answer the token check: "+err.Error(), "")
			return
		}
	}
	d.checks = append(d.checks, tokenCheck(cred, scopes, d.offline))
}

// tokenCheck judges the token. scopes is the zero value when offline is
// set.
func tokenCheck(cred pluginmgr.RegistryCredential, scopes pluginmgr.TokenScopes, offline bool) check {
	c := check{Name: "token " + cred.Host, Status: statusOK}
	switch {
	case scopes.Rejected:
		c.Status = statusFail
		c.Detail = fmt.Sprintf("GitHub rejects %s: the token is expired, revoked or malformed; %s denies every request that carries it", cred.Sent, cred.Host)
		c.Fix = tokenFix(cred, false)
	case cred.FineGrained:
		c.Status = statusWarn
		c.Detail = fmt.Sprintf("%s holds a fine-grained personal access token; GitHub Packages accepts classic tokens only, so %s denies private packages", cred.Sent.Label(), cred.Host)
		c.Fix = tokenFix(cred, false)
	case offline:
		c.Status, c.Detail = statusSkip, "--offline"
	case !scopes.Known:
		c.Detail = "GitHub does not list the scopes of this token type; lfed cannot check read:packages"
	case !scopes.ReadsPackages():
		list := "no scopes"
		if len(scopes.Scopes) > 0 {
			list = "the scopes " + strings.Join(scopes.Scopes, ", ")
		}
		c.Status = statusWarn
		c.Detail = fmt.Sprintf("the token has %s; without read:packages, %s denies private packages", list, cred.Host)
		c.Fix = tokenFix(cred, true)
	default:
		c.Detail = "scopes: " + strings.Join(scopes.Scopes, ", ")
	}
	return c
}

// tokenFix names the action that puts a classic token with read:packages
// in the source that lfed reads. addScope is true when the token is a
// classic token that lacks the scope only.
func tokenFix(cred pluginmgr.RegistryCredential, addScope bool) string {
	if addScope && cred.Sent == pluginmgr.CredentialGH {
		return `run "gh auth refresh -s read:packages"`
	}
	return pluginmgr.ClassicTokenFix(cred.Sent, cred.Host)
}

// explain splits a registry error into a detail and a fix. A denied
// request reports the HTTP status and the credential that lfed sent.
func explain(err error) (detail, fix string) {
	var denied *pluginmgr.DeniedError
	if !errors.As(err, &denied) {
		return err.Error(), ""
	}
	detail = fmt.Sprintf("HTTP %d; lfed sent %s", denied.Status, denied.Sent)
	if denied.FineGrained {
		detail += ", a fine-grained personal access token"
	}
	return detail, denied.Fix()
}

func (d *doctor) catalog(c pluginmgr.CatalogReport) {
	name := "catalog " + c.Alias
	location := fmt.Sprintf("%s (from %s)", c.Ref, c.Origin)
	switch {
	case c.Err != nil && c.Ref == "":
		d.add(name, statusFail, c.Err.Error(), "")
	case c.Err != nil:
		detail, fix := explain(c.Err)
		d.add(name, statusFail, location+"; "+detail, fix)
	case !c.Fetched:
		d.add(name, statusSkip, location+"; --offline", "")
	case c.Registry == "":
		d.add(name, statusOK, fmt.Sprintf("%s; %d plugins; lfed does not verify a file catalog", location, c.Plugins), "")
	default:
		d.add(name, statusOK, fmt.Sprintf("%s; %d plugins; signature verified", location, c.Plugins), "")
	}
}

func (d *doctor) plugin(ctx context.Context, r pluginmgr.PluginReport, aliases map[string]bool) {
	name := "plugin " + r.Name
	if r.Err != nil {
		d.add(name, statusFail, r.Err.Error(), `install the plugin again with "lfed plugin install"`)
		return
	}
	p := r.Plugin
	detail := fmt.Sprintf("%s from %s", p.Manifest.Version, p.Source)

	var incompatible *pluginmgr.IncompatibleError
	if err := pluginmgr.CheckLfedVersion(p.Manifest.RequiresLfed, d.f.Version); errors.As(err, &incompatible) {
		d.add(name, statusFail, fmt.Sprintf("%s; the plugin requires lfed %s; this lfed is %s", detail, incompatible.Requires, incompatible.Running),
			fmt.Sprintf(`run "lfed plugin upgrade %s" or "lfed update"`, r.Name))
		return
	} else if err != nil {
		d.add(name, statusFail, detail+"; "+err.Error(), `install the plugin again with "lfed plugin install"`)
		return
	}

	if alias := pluginmgr.CatalogLabel(p.Source.Catalog); p.Source.Type == pluginmgr.SourceCatalog && aliases != nil && !aliases[alias] {
		d.add(name, statusWarn,
			fmt.Sprintf(`%s; config.yaml has no plugin catalog %s, so "lfed plugin upgrade" cannot resolve the plugin`, detail, alias),
			fmt.Sprintf(`run "lfed plugin catalog add %s <ref>"`, alias))
		return
	}

	switch {
	case !fromRegistry(p.Source):
		d.add(name, statusOK, detail, "")
	case d.offline:
		d.add(name, statusOK, detail+"; registry not checked: --offline", "")
	default:
		newest, upgrade, err := pluginmgr.ProbeSource(ctx, p, d.f.Version)
		switch {
		case err != nil:
			reason, fix := explain(err)
			d.add(name, statusFail, detail+"; "+reason, fix)
		case upgrade:
			d.add(name, statusWarn, fmt.Sprintf("%s; %s is available", detail, newest), fmt.Sprintf(`run "lfed plugin upgrade %s"`, r.Name))
		default:
			d.add(name, statusOK, fmt.Sprintf("%s; the newest release for this lfed is %s", detail, newest), "")
		}
	}
}

func (d *doctor) prerequisites(plugin string, reqs []sdkplugin.Prerequisite) {
	for _, req := range pluginmgr.MissingPrerequisites(reqs) {
		detail := req.Binary + " is not on PATH"
		if req.Why != "" {
			detail += "; " + req.Why
		}
		d.add("plugin "+plugin+" prerequisite "+req.Binary, statusWarn, detail, req.Install)
	}
}
