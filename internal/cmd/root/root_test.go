package root

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"go.ed.linuxfoundation.org/lfed/internal/cmdutil"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/internal/pluginmgr"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	sdkplugin "go.ed.linuxfoundation.org/lfed/sdk/plugin"
)

var lfedBin string

func TestMain(m *testing.M) {
	goBin, err := exec.LookPath("go")
	if err == nil && runtime.GOOS != "windows" {
		dir, err := os.MkdirTemp("", "lfed-root-test")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		lfedBin = filepath.Join(dir, "lfed")
		build := exec.Command(goBin, "build", "-ldflags", "-X go.ed.linuxfoundation.org/lfed/internal/build.Version=0.1.0", "-o", lfedBin, "../../../cmd/lfed")
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "build lfed:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	if lfedBin != "" {
		os.RemoveAll(filepath.Dir(lfedBin))
	}
	os.Exit(code)
}

func newFactory() (*cmdutil.Factory, *bytes.Buffer, *bytes.Buffer) {
	ios, _, out, errOut := iostreams.Test()
	f := &cmdutil.Factory{
		IOStreams: ios,
		Version:   "0.1.0",
		Context:   func() (contexts.Context, error) { return contexts.Context{}, contexts.ErrNoContext },
	}
	return f, out, errOut
}

func writePlugin(t *testing.T, dir, name, summary, script string) {
	t.Helper()
	pdir := filepath.Join(dir, name)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if err := os.WriteFile(filepath.Join(pdir, pluginmgr.BinaryName(name)), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := sdkplugin.Manifest{SchemaVersion: "1", Name: name, Version: "1.0.0", Summary: summary, RequiresLfed: ">=0.1.0 <1"}
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(pdir, pluginmgr.ManifestFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

const echoScript = `#!/bin/sh
if [ "$1" = "__complete" ]; then
  echo "greet	Say hello"
  echo ":4"
  exit 0
fi
env | grep '^LFED_' | sort
echo "args: $*"
`

func installEcho(t *testing.T) string {
	t.Helper()
	if lfedBin == "" {
		t.Skip("lfed binary not built")
	}
	dir := t.TempDir()
	writePlugin(t, dir, "echo", "Echo the contract", echoScript)
	return dir
}

func runLfed(t *testing.T, pluginDir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(lfedBin, args...)
	cmd.Env = append(os.Environ(),
		"LFED_PLUGIN_DIR="+pluginDir,
		"LFED_CONFIG_DIR="+t.TempDir(),
		"LFED_CONTEXT=",
		"LFED_OUTPUT=stale",
		"LFED_JQ=stale",
	)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("run lfed: %v", err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}
