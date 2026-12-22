package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	oras "oras.land/oras-go/v2"
	"oras.land/oras-go/v2/registry/remote"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/config"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	sdkplugin "go.ed.linuxfoundation.org/lfed/sdk/plugin"
)

func writeFake(t *testing.T, dir, name, version, summary string) {
	t.Helper()
	writeFakeRequiring(t, dir, name, version, summary, ">=0.1.0 <1")
}

func writeFakeRequiring(t *testing.T, dir, name, version, summary, requires string) {
	t.Helper()
	pdir := filepath.Join(dir, name)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, pluginmgr.BinaryName(name)), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := sdkplugin.Manifest{SchemaVersion: "1", Name: name, Version: version, Summary: summary, RequiresLfed: requires}
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(pdir, pluginmgr.ManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// newFactory returns a factory whose stdout is not a terminal. format is
// "json" for --json; any other value prints the piped table.
func newFactory(format string) (*cmdutil.Factory, *bytes.Buffer, *bytes.Buffer) {
	ios, _, out, errOut := iostreams.Test()
	return &cmdutil.Factory{IOStreams: ios, Version: "0.1.0", JSON: format == "json"}, out, errOut
}

func execute(t *testing.T, f *cmdutil.Factory, args ...string) error {
	t.Helper()
	return executeContext(context.Background(), t, f, args...)
}

func executeContext(ctx context.Context, t *testing.T, f *cmdutil.Factory, args ...string) error {
	t.Helper()
	cmd := NewCmd(f)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(args)
	cmd.SetOut(f.IOStreams.Out)
	cmd.SetErr(f.IOStreams.ErrOut)
	return cmd.ExecuteContext(ctx)
}

func run(t *testing.T, outputFlag string, args ...string) string {
	t.Helper()
	f, out, _ := newFactory(outputFlag)
	if err := execute(t, f, args...); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return out.String()
}

func TestListEmpty(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	f, out, errOut := newFactory("table")
	if err := execute(t, f, "list"); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || !strings.HasPrefix(errOut.String(), "No plugins installed.") {
		t.Errorf("stdout = %q, stderr = %q; want no line on stdout and a hint on stderr", out.String(), errOut.String())
	}
	f, out, errOut = newFactory("json")
	if err := execute(t, f, "list"); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "[]" || errOut.Len() != 0 {
		t.Errorf("json: stdout = %q, stderr = %q", out.String(), errOut.String())
	}
}

func TestListTwo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writeFakeRequiring(t, dir, "placement", "0.3.0", "Placement reference data", ">=9.0.0")
	writeFake(t, dir, "hello", "0.0.1", "Say hello")

	got := run(t, "table", "list")
	want := "hello\t0.0.1\tok\t-\tunknown\tSay hello\n" +
		"placement\t0.3.0\tneeds lfed >=9.0.0\t-\tunknown\tPlacement reference data\n"
	if got != want {
		t.Fatalf("piped list = %q, want %q", got, want)
	}

	f, out, _ := newFactory("table")
	f.IOStreams.SetStdoutTTY(true)
	if err := execute(t, f, "list"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "NAME ") || !strings.HasPrefix(lines[1], "hello ") || !strings.Contains(lines[2], "needs lfed >=9.0.0") {
		t.Errorf("terminal list = %q", out.String())
	}

	var rows []struct {
		sdkplugin.Manifest
		Compatible bool `json:"compatible"`
	}
	if err := json.Unmarshal([]byte(run(t, "json", "list")), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "hello" || !rows[0].Compatible || rows[1].RequiresLfed != ">=9.0.0" || rows[1].Compatible {
		t.Errorf("json = %+v", rows)
	}

	f, out, _ = newFactory("table")
	f.JQ = ".[].name"
	if err := execute(t, f, "list"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "hello\nplacement\n" {
		t.Errorf("jq output = %q", out.String())
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writeFake(t, dir, "hello", "0.0.1", "Say hello")
	writeFake(t, dir, "bye", "0.0.1", "Say bye")

	f, out, errOut := newFactory("table")
	if err := execute(t, f, "remove", "hello"); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || errOut.String() != "removed plugin hello\n" {
		t.Errorf("stdout %q, stderr %q; want the receipt on stderr only", out.String(), errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "hello")); !os.IsNotExist(err) {
		t.Errorf("plugin dir still exists: %v", err)
	}

	f, out, errOut = newFactory("json")
	if err := execute(t, f, "remove", "bye"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\n  \"name\": \"bye\",\n  \"outcome\": \"removed\"\n}\n" || errOut.Len() != 0 {
		t.Errorf("json: stdout %q, stderr %q", out.String(), errOut.String())
	}

	// A second remove asks for a state that holds already.
	f, out, _ = newFactory("json")
	if err := execute(t, f, "remove", "bye"); err != nil {
		t.Fatalf("remove of a plugin that is not installed: %v", err)
	}
	if out.String() != "{\n  \"name\": \"bye\",\n  \"outcome\": \"unchanged\"\n}\n" {
		t.Errorf("second remove: stdout %q", out.String())
	}

	f, out, errOut = newFactory("table")
	f.Quiet = true
	if err := execute(t, f, "remove", "nosuch"); err != nil || out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("--quiet: err %v, stdout %q, stderr %q", err, out.String(), errOut.String())
	}
}

func TestRemoveRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "plugins")
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writeFake(t, dir, "hello", "0.0.1", "Say hello")
	for _, name := range []string{"..", "../..", "a/../..", "/"} {
		f, _, errOut := newFactory("table")
		if err := execute(t, f, "remove", name); err != nil || !strings.Contains(errOut.String(), "(unchanged)") {
			t.Errorf("remove %q: err = %v, stderr = %q; want unchanged", name, err, errOut.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "hello", pluginmgr.ManifestFile)); err != nil {
		t.Fatalf("plugin removed: %v", err)
	}
}

func TestUpgradeReportsFailures(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writeFake(t, dir, "hello", "0.0.1", "Say hello")

	f, out, _ := newFactory("json")
	err := execute(t, f, "upgrade", "nosuch", "hello")
	var notFound *pluginmgr.NotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("err = %v, want *NotFoundError", err)
	}
	var results []pluginmgr.UpgradeResult
	if err := json.Unmarshal(out.Bytes(), &results); err != nil {
		t.Fatalf("stdout %q: %v", out.String(), err)
	}
	if len(results) != 2 || results[0].Name != "nosuch" || results[0].Error == "" || results[1].Name != "hello" || results[1].Error != "" {
		t.Errorf("results = %+v", results)
	}

	f, out, _ = newFactory("table")
	_ = execute(t, f, "upgrade", "nosuch", "hello")
	if !strings.Contains(out.String(), "failed: ") || !strings.Contains(out.String(), "source unknown") {
		t.Errorf("table = %q", out.String())
	}
}

func TestUpgradeSpinner(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writeFake(t, dir, "hello", "0.0.1", "Say hello")

	t.Run("tty", func(t *testing.T) {
		f, out, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		if !strings.Contains(got, "Upgrading plugins") || !strings.HasSuffix(got, "\r\x1b[K") {
			t.Errorf("stderr = %q; want label then erased line", got)
		}
		if !strings.Contains(out.String(), "hello\t0.0.1\t") {
			t.Errorf("stdout = %q", out.String())
		}
	})

	t.Run("dry run", func(t *testing.T) {
		f, _, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade", "--dry-run"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		if !strings.Contains(got, "Checking plugin upgrades") || !strings.HasSuffix(got, "\r\x1b[K") {
			t.Errorf("stderr = %q; want dry-run label then erased line", got)
		}
	})

	t.Run("non-tty", func(t *testing.T) {
		f, _, errOut := newFactory("table")
		if err := execute(t, f, "upgrade"); err != nil {
			t.Fatal(err)
		}
		if errOut.Len() != 0 {
			t.Errorf("stderr = %q; want nothing without TTY", errOut.String())
		}
	})

	t.Run("quiet suppresses spinner", func(t *testing.T) {
		f, _, errOut := newFactory("table")
		f.Quiet = true
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade"); err != nil {
			t.Fatal(err)
		}
		if errOut.Len() != 0 {
			t.Errorf("stderr = %q; want nothing under --quiet", errOut.String())
		}
	})

	t.Run("verbose overrides quiet", func(t *testing.T) {
		f, _, errOut := newFactory("table")
		f.Quiet = true
		f.Debug = true
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		if !strings.Contains(got, "Upgrading plugins") || !strings.HasSuffix(got, "\r\x1b[K") {
			t.Errorf("stderr = %q; want spinner under --quiet --verbose", got)
		}
	})

	t.Run("erases before hint on empty dir", func(t *testing.T) {
		t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
		f, _, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		eraseIdx := strings.LastIndex(got, "\r\x1b[K")
		hintIdx := strings.Index(got, noPluginsHint)
		if eraseIdx < 0 || hintIdx < 0 || eraseIdx > hintIdx {
			t.Errorf("stderr = %q; want spinner erased before empty hint", got)
		}
	})

	t.Run("erases on error", func(t *testing.T) {
		f, _, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		err := execute(t, f, "upgrade", "nosuch")
		var notFound *pluginmgr.NotFoundError
		if !errors.As(err, &notFound) {
			t.Fatalf("err = %v, want *NotFoundError", err)
		}
		got := errOut.String()
		if !strings.Contains(got, "Upgrading plugins") || !strings.HasSuffix(got, "\r\x1b[K") {
			t.Errorf("stderr = %q; want spinner erased on error", got)
		}
	})
}

func publishTestPlugin(t *testing.T, host, name, version, binPath string) {
	t.Helper()
	binData, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: pluginmgr.BinaryName(name), Mode: 0o755, Size: int64(len(binData))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binData); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	repo, err := remote.NewRepository(host + "/plugins/" + name)
	if err != nil {
		t.Fatal(err)
	}
	repo.PlainHTTP = true
	layer, err := oras.PushBytes(ctx, repo, pluginmgr.LayerMediaType, archive.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	manifestData, err := json.Marshal(sdkplugin.Manifest{
		SchemaVersion: sdkplugin.ManifestSchemaVersion,
		Name:          name,
		Version:       version,
		Summary:       "Test plugin for lfed plugin install",
		RequiresLfed:  ">=0.1.0 <1",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := oras.PushBytes(ctx, repo, pluginmgr.ConfigMediaType, manifestData)
	if err != nil {
		t.Fatal(err)
	}
	desc, err := oras.PackManifest(ctx, repo, oras.PackManifestVersion1_1, pluginmgr.ArtifactType, oras.PackManifestOptions{
		ConfigDescriptor:    &cfg,
		Layers:              []ocispec.Descriptor{layer},
		ManifestAnnotations: map[string]string{ocispec.AnnotationCreated: "2026-01-01T00:00:00Z"},
	})
	if err != nil {
		t.Fatal(err)
	}
	desc.Platform = &ocispec.Platform{OS: runtime.GOOS, Architecture: runtime.GOARCH}
	idx := ocispec.Index{
		Versioned: specs.Versioned{SchemaVersion: 2},
		MediaType: ocispec.MediaTypeImageIndex,
		Annotations: map[string]string{
			ocispec.AnnotationVersion:        version,
			pluginmgr.AnnotationName:         name,
			pluginmgr.AnnotationRequiresLfed: ">=0.1.0 <1",
		},
		Manifests: []ocispec.Descriptor{desc},
	}
	idxData, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	idxDesc := ocispec.Descriptor{MediaType: ocispec.MediaTypeImageIndex, Digest: digest.FromBytes(idxData), Size: int64(len(idxData))}
	if err := repo.Manifests().PushReference(ctx, idxDesc, bytes.NewReader(idxData), version); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeSpinnerEmitsUnsignedWarningAfterErase(t *testing.T) {
	srv := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	t.Setenv("LFED_CATALOG", writeCatalog(t, t.TempDir(), "empty.json"))
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")

	bin := buildPlugin(t, "alpha")
	publishTestPlugin(t, host, "alpha", "0.0.1", bin)

	writeInstalledOCI := func(t *testing.T, dir string) {
		t.Helper()
		writeFake(t, dir, "alpha", "0.0.0", "Old")
		rec := map[string]any{
			"schema_version": "1",
			"name":           "alpha",
			"version":        "0.0.0",
			"summary":        "Old",
			"requires_lfed":  ">=0.1.0 <1",
			"source":         pluginmgr.Source{Type: pluginmgr.SourceOCI, Ref: host + "/plugins/alpha", Version: "0.0.0"},
		}
		data, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "alpha", pluginmgr.ManifestFile), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("dry run emits no unsigned warning", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("LFED_PLUGIN_DIR", dir)
		writeInstalledOCI(t, dir)
		f, _, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade", "--dry-run", "--allow-unsigned", "alpha"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		if !strings.Contains(got, "Checking plugin upgrades") || !strings.HasSuffix(got, "\r\x1b[K") {
			t.Errorf("stderr = %q; want dry-run spinner erased with no warning", got)
		}
	})

	t.Run("warning follows spinner erase", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("LFED_PLUGIN_DIR", dir)
		writeInstalledOCI(t, dir)
		f, _, errOut := newFactory("table")
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade", "--allow-unsigned", "alpha"); err != nil {
			t.Fatal(err)
		}
		got := errOut.String()
		eraseIdx := strings.LastIndex(got, "\r\x1b[K")
		warnIdx := strings.Index(got, "warning: ")
		if eraseIdx < 0 || warnIdx < 0 || eraseIdx > warnIdx {
			t.Errorf("stderr = %q; want spinner erased before unsigned warning", got)
		}
		if !strings.Contains(got[warnIdx:], "installed without signature verification\n") {
			t.Errorf("stderr = %q; want unsigned warning text", got)
		}
	})

	t.Run("quiet suppresses spinner and unsigned warning", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("LFED_PLUGIN_DIR", dir)
		writeInstalledOCI(t, dir)
		f, _, errOut := newFactory("table")
		f.Quiet = true
		f.IOStreams.SetStderrTTY(true)
		if err := execute(t, f, "upgrade", "--allow-unsigned", "alpha"); err != nil {
			t.Fatal(err)
		}
		if errOut.Len() != 0 {
			t.Errorf("stderr = %q; want nothing under --quiet", errOut.String())
		}
	})
}

func TestGroupWithoutSubcommandPrintsHelp(t *testing.T) {
	f, out, _ := newFactory("table")
	if err := execute(t, f); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Available Commands") {
		t.Errorf("output = %q, want help", out.String())
	}
}

func TestCatalogAddListRemove(t *testing.T) {
	t.Setenv("LFED_CONFIG_DIR", t.TempDir())
	f, out, _ := newFactory("table")
	f.Config = config.Load

	cases := []struct {
		args []string
		err  string
	}{
		{[]string{"catalog", "add", "Acme", "ghcr.io/acme/catalog:latest"}, "must match"},
		{[]string{"catalog", "add", "localhost", "ghcr.io/acme/catalog:latest"}, "reserved"},
		{[]string{"catalog", "add", "acme", "ghcr.io/acme/catalog"}, "needs a tag or digest"},
		{[]string{"catalog", "add", "acme", "ghcr.io/acme/catalog:latest"}, "needs --signer-issuer"},
		{[]string{"catalog", "add", "acme", "ghcr.io/acme/catalog:latest", "--signer-issuer", "https://i"}, "together"},
	}
	for _, c := range cases {
		if err := execute(t, f, c.args...); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.err)
		}
	}

	if err := execute(t, f, "catalog", "add", "acme", "ghcr.io/acme/catalog:latest", "--signer-issuer", "https://i", "--signer-identity", "https://id"); err != nil {
		t.Fatal(err)
	}
	if err := execute(t, f, "catalog", "add", "team", "./team.json"); err != nil {
		t.Fatal(err)
	}
	err := execute(t, f, "catalog", "add", "acme", "ghcr.io/other/catalog:latest", "--signer-issuer", "https://i", "--signer-identity", "https://id")
	if err == nil || !strings.Contains(err.Error(), "exists") || clierr.ExitCode(err) != 5 || clierr.RunOf(err) != "lfed plugin catalog remove acme" {
		t.Errorf("alias with another ref: err = %v", err)
	}
	// The same alias, ref and signer again is the state that holds already.
	if err := execute(t, f, "catalog", "add", "team", "./team.json"); err != nil {
		t.Errorf("identical add: err = %v", err)
	}
	cfg, err := config.Load()
	if err != nil || len(cfg.Catalogs) != 2 || cfg.Catalogs["acme"].Signer.Identity != "https://id" || cfg.Catalogs["team"].Ref != "./team.json" {
		t.Fatalf("config = %+v, %v", cfg, err)
	}

	out.Reset()
	if err := execute(t, f, "catalog", "list"); err != nil {
		t.Fatal(err)
	}
	want := "default\t" + pluginmgr.DefaultCatalog + "\t" + pluginmgr.DefaultCatalogIdentity + "\n" +
		"acme\tghcr.io/acme/catalog:latest\thttps://id\n" +
		"team\t./team.json\t-\n"
	if out.String() != want {
		t.Errorf("list = %q, want %q", out.String(), want)
	}

	if err := execute(t, f, "catalog", "remove", "acme"); err != nil {
		t.Fatal(err)
	}
	if err := execute(t, f, "catalog", "remove", "team"); err != nil {
		t.Fatal(err)
	}
	if err := execute(t, f, "catalog", "remove", "team"); err != nil {
		t.Errorf("remove of a catalog that is not in the config: err = %v", err)
	}
	cfg, err = config.Load()
	if err != nil || cfg.Catalogs != nil {
		t.Errorf("config after remove = %+v, %v", cfg, err)
	}
}

func buildPlugin(t *testing.T, name string) string {
	t.Helper()
	return buildPluginNeeding(t, name, "")
}

func buildPluginNeeding(t *testing.T, name, needs string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "lfed-"+name)
	build := exec.Command("go", "build", "-ldflags", "-X main.name="+name+" -X main.needs="+needs, "-o", bin, "./testdata/namedplugin")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", name, err, out)
	}
	return bin
}

func installed(t *testing.T, dir, name string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(dir, name, pluginmgr.ManifestFile))
	return err == nil
}

func TestInstallSeveral(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	alpha, beta := buildPlugin(t, "alpha"), buildPlugin(t, "beta")

	f, _, _ := newFactory("table")
	if err := execute(t, f, "install", alpha, beta); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alpha", "beta"} {
		if !installed(t, dir, name) {
			t.Errorf("%s not installed", name)
		}
	}
}

func TestInstallContinuesPastFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	alpha, beta := buildPlugin(t, "alpha"), buildPlugin(t, "beta")
	bogus := filepath.Join(t.TempDir(), "lfed-missing")

	f, _, _ := newFactory("table")
	err := execute(t, f, "install", alpha, bogus, beta)
	if err == nil || !strings.HasPrefix(err.Error(), bogus+": ") {
		t.Fatalf("err = %v, want prefix %q", err, bogus+": ")
	}
	for _, name := range []string{"alpha", "beta"} {
		if !installed(t, dir, name) {
			t.Errorf("%s not installed", name)
		}
	}
}

func TestInstallOneFailureKeepsBareError(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	bogus := filepath.Join(t.TempDir(), "lfed-missing")

	f, _, _ := newFactory("table")
	err := execute(t, f, "install", bogus)
	_, want := pluginmgr.Install(context.Background(), f, bogus, pluginmgr.Options{})
	if err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func TestInstallRequiresArgument(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	f, _, _ := newFactory("table")
	if err := execute(t, f, "install"); err == nil {
		t.Error("install with no argument succeeded")
	}
}

func TestInstallStopsWhenCanceled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	alpha, beta := buildPlugin(t, "alpha"), buildPlugin(t, "beta")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	f, _, _ := newFactory("table")
	err := executeContext(ctx, t, f, "install", alpha, beta)
	if err != context.Canceled {
		t.Errorf("err = %v, want only %v", err, context.Canceled)
	}
	if installed(t, dir, "alpha") || installed(t, dir, "beta") {
		t.Error("a plugin was installed after cancellation")
	}
}

func TestInstallKeepsEarlierFailuresWhenCanceled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	src := t.TempDir()
	bogus := filepath.Join(src, "lfed-missing")
	started := filepath.Join(src, "started")
	blocker := filepath.Join(src, "lfed-blocker")
	t.Setenv("LFED_TEST_STARTED", started)
	script := "#!/bin/sh\n: > \"$LFED_TEST_STARTED\"\nexec sleep 60\n"
	if err := os.WriteFile(blocker, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	beta := buildPlugin(t, "beta")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	f, _, _ := newFactory("table")
	err := executeContext(ctx, t, f, "install", bogus, blocker, beta)
	if err == nil || !strings.HasPrefix(err.Error(), bogus+": ") || strings.Contains(err.Error(), blocker) {
		t.Errorf("err = %v, want only the failure of %s", err, bogus)
	}
	if errors.Is(err, context.Canceled) {
		t.Errorf("err wraps context.Canceled, so main would print nothing: %v", err)
	}
	if installed(t, dir, "beta") {
		t.Error("beta was installed after cancellation")
	}
}

func TestInstallWarnsAboutMissingPrerequisite(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	bin := buildPluginNeeding(t, "needy", "lfed-test-no-such-binary")

	f, out, errOut := newFactory("table")
	if err := execute(t, f, "install", bin); err != nil {
		t.Fatal(err)
	}
	want := "warning: plugin needy needs lfed-test-no-such-binary, which is not on PATH: renders output; install it with: brew install lfed-test-no-such-binary\n"
	if !strings.Contains(errOut.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", errOut.String(), want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}

	f, _, errOut = newFactory("table")
	f.Quiet = true
	if err := execute(t, f, "install", bin); err != nil {
		t.Fatal(err)
	}
	if errOut.Len() != 0 {
		t.Errorf("--quiet stderr = %q", errOut.String())
	}

	f, out, _ = newFactory("json")
	if err := execute(t, f, "install", bin); err != nil {
		t.Fatal(err)
	}
	var results []installResult
	if err := json.Unmarshal(out.Bytes(), &results); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(results) != 1 || len(results[0].MissingPrerequisites) != 1 ||
		results[0].MissingPrerequisites[0] != (sdkplugin.Prerequisite{Binary: "lfed-test-no-such-binary", Why: "renders output", Install: "brew install lfed-test-no-such-binary"}) {
		t.Errorf("json = %s", out)
	}
}

func TestInstallSilentWhenPrerequisiteOnPath(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	pathDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pathDir, "lfed-test-present"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := buildPluginNeeding(t, "content", "lfed-test-present")
	t.Setenv("PATH", pathDir)

	f, _, errOut := newFactory("table")
	if err := execute(t, f, "install", bin); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(errOut.String(), "warning") {
		t.Errorf("stderr = %q", errOut.String())
	}

	f, out, _ := newFactory("json")
	if err := execute(t, f, "install", bin); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "missing_prerequisites") {
		t.Errorf("json = %s", out)
	}
}
