package root

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/internal/config"
	"go.ed.linuxfoundation.org/lfed/internal/contexts"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func TestExecForwardsArgsAndContract(t *testing.T) {
	dir := installEcho(t)
	out, errOut, code := runLfed(t, dir, "--json", "--jq", ".x", "echo", "a", "b")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{
		"LFED_CLI_VERSION=",
		"LFED_CONTEXT=\n",
		"LFED_API_BASE_URL=\n",
		"LFED_OUTPUT=json\n",
		"LFED_JQ=.x\n",
		"LFED_REEXEC=" + lfedBin + "\n",
		"LFED_DEBUG=\n",
		"LFED_QUIET=\n",
		"args: a b\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// The flags before the plugin name belong to lfed. The plugin learns them
// from the environment.
func TestGlobalFlagsBeforePluginReachItsEnvironment(t *testing.T) {
	dir := installEcho(t)
	out, errOut, code := runLfed(t, dir, "--quiet", "echo")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "LFED_QUIET=1\n") || !strings.Contains(out, "LFED_OUTPUT=table\n") {
		t.Errorf("output lacks LFED_QUIET=1 or LFED_OUTPUT=table:\n%s", out)
	}
	out, _, _ = runLfed(t, dir, "-v", "echo")
	if !strings.Contains(out, "LFED_DEBUG=1\n") {
		t.Errorf("-v did not set LFED_DEBUG=1:\n%s", out)
	}
}

func TestExecLeavesPluginFlagsAlone(t *testing.T) {
	dir := installEcho(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"echo", "--output", "file.bin"}, "args: --output file.bin\n"},
		{[]string{"echo", "--json", "--jq", "."}, "args: --json --jq .\n"},
		{[]string{"echo", "-q", "prod", "-v"}, "args: -q prod -v\n"},
		{[]string{"echo", "-h"}, "args: -h\n"},
		{[]string{"echo", "--help"}, "args: --help\n"},
		{[]string{"echo", "-c", "prod", "--context=dev"}, "args: -c prod --context=dev\n"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, errOut, code := runLfed(t, dir, tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output lacks %q:\n%s", tc.want, out)
			}
			if !strings.Contains(out, "LFED_OUTPUT=table\n") || !strings.Contains(out, "LFED_QUIET=\n") {
				t.Errorf("host consumed a plugin flag:\n%s", out)
			}
		})
	}
}

func TestExecDebugFlag(t *testing.T) {
	dir := installEcho(t)
	cmd := exec.Command(lfedBin, "echo")
	cmd.Env = append(os.Environ(), "LFED_PLUGIN_DIR="+dir, "LFED_CONFIG_DIR="+t.TempDir(), "LFED_CONTEXT=", "LFED_DEBUG=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "LFED_DEBUG=1\n") {
		t.Errorf("output lacks LFED_DEBUG=1:\n%s", out)
	}
}

func TestExecPassesExitCode(t *testing.T) {
	if lfedBin == "" {
		t.Skip("lfed binary not built")
	}
	dir := t.TempDir()
	writePlugin(t, dir, "fail", "Always fails", "#!/bin/sh\nexit 13\n")
	if _, _, code := runLfed(t, dir, "fail"); code != 13 {
		t.Errorf("exit %d, want 13", code)
	}
}

func TestCompletePassesThroughPlugin(t *testing.T) {
	dir := installEcho(t)
	out, _, code := runLfed(t, dir, "__complete", "echo", "gr")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(out, "greet\tSay hello\n:4\n") {
		t.Errorf("completion = %q", out)
	}
}

func TestHelpForAPluginRunsThePluginHelp(t *testing.T) {
	dir := installEcho(t)
	out, errOut, code := runLfed(t, dir, "help", "echo", "greet")
	if code != 0 || !strings.Contains(out, "args: greet --help\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// The built binary: what the user sees for a mistake, in both forms.
func TestErrorFormsAndExitCodes(t *testing.T) {
	if lfedBin == "" {
		t.Skip("lfed binary not built")
	}
	cases := []struct {
		args   []string
		code   int
		stderr string
	}{
		{[]string{"contxt"}, 2, "lfed: unknown command \"contxt\" for \"lfed\"; did you mean \"context\"?\nrun: lfed --help\n"},
		{[]string{"context", "us"}, 2, "lfed: unknown command \"us\" for \"lfed context\"; did you mean \"use\"?\nrun: lfed context --help\n"},
		{[]string{"context", "use"}, 2, "lfed: missing argument; usage: lfed context use <dev|staging|prod> [flags]\nrun: lfed context use --help\n"},
		{[]string{"version", "extra"}, 2, "lfed: unexpected argument \"extra\"; usage: lfed version [flags]\nrun: lfed version --help\n"},
		{[]string{"context", "current"}, 2, "lfed: no context is set\nrun: lfed context use <dev|staging|prod>\n"},
		{[]string{"plugin", "info", "nosuch"}, 4, "lfed: plugin \"nosuch\" is not installed\nrun: lfed plugin list\n"},
		{[]string{"plugin", "info", "nosuch", "--json"}, 4, `{"error":{"code":"NOT_FOUND","exit_code":4,"message":"plugin \"nosuch\" is not installed","run":"lfed plugin list","retryable":false}}` + "\n"},
		{[]string{"--json", "context", "current"}, 2, `{"error":{"code":"USAGE","exit_code":2,"message":"no context is set","run":"lfed context use <dev|staging|prod>","retryable":false}}` + "\n"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, errOut, code := runLfed(t, t.TempDir(), tc.args...)
			if code != tc.code || errOut != tc.stderr || out != "" {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q\n  want %q", code, tc.code, out, errOut, tc.stderr)
			}
		})
	}
}

func TestRunUnknownCommandExits2(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	f, _, _ := newFactory()
	err := Run(context.Background(), f, []string{"nosuch", "x"})
	if err == nil || !strings.HasPrefix(err.Error(), `unknown command "nosuch" for "lfed"`) {
		t.Fatalf("err = %v (%T)", err, err)
	}
	if clierr.ExitCode(err) != 2 || clierr.RunOf(err) != "lfed --help" {
		t.Errorf("exit = %d, run = %q; want 2 and the help command", clierr.ExitCode(err), clierr.RunOf(err))
	}
}

func TestUsageErrorsExit2(t *testing.T) {
	t.Setenv("LFED_PLUGIN_DIR", t.TempDir())
	tests := []struct {
		args []string
		run  string
	}{
		{[]string{"--bogus"}, "lfed --help"},
		{[]string{"context", "nosuchcmd"}, "lfed context --help"},
		{[]string{"context", "list", "--bogus"}, "lfed context list --help"},
		{[]string{"context", "use"}, "lfed context use --help"},
		{[]string{"context", "use", "bogus"}, "lfed context use --help"},
		{[]string{"-c"}, "lfed --help"},
		// cobra parses a flag before the command name on the root command.
		{[]string{"-o", "json", "version"}, "lfed --help"},
		{[]string{"--json=maybe", "version"}, "lfed --help"},
		{[]string{"help", "nosuch"}, "lfed --help"},
		{[]string{"help", "plugin", "nosuch"}, "lfed plugin --help"},
		{[]string{"update", "1.0.0", "extra"}, "lfed update --help"},
		// A --jq expression that does not compile fails before the command runs.
		{[]string{"context", "list", "--jq", ".["}, "lfed context list --help"},
	}
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			f, _, _ := newFactory()
			err := Run(context.Background(), f, tc.args)
			if err == nil || clierr.CodeOf(err) != clierr.Usage {
				t.Fatalf("err = %v (%T), want a usage error", err, err)
			}
			if got := clierr.RunOf(err); got != tc.run {
				t.Errorf("run = %q, want %q", got, tc.run)
			}
		})
	}
}

func TestParentDisplayFlagsDoNotDispatch(t *testing.T) {
	dir := installEcho(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--help", "context", "use", "dev"}, "Available Commands:"},
		{[]string{"plugin", "-h", "remove", "echo"}, "lfed plugin <command>"},
		{[]string{"--version", "echo", "fail"}, "lfed 0.1.0 ("},
		{[]string{"--help", "echo", "fail"}, "Available Commands:"},
	} {
		out, stderr, code := runLfed(t, dir, tc.args...)
		if code != 0 || stderr != "" || !strings.Contains(out, tc.want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", tc.args, code, out, stderr)
		}
	}
	if _, err := os.Stat(dir + "/echo/lfed-echo"); err != nil {
		t.Fatalf("help changed the installed plugin: %v", err)
	}
}

func TestHelpFilterErrorsReachTheCaller(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
		kind clierr.Code
	}{
		{[]string{"context", "list", "--help", "--jq", ".["}, 2, clierr.Usage},
		{[]string{"help", "context", "--jq", ".missing[]"}, 1, clierr.General},
	} {
		out, stderr, code := runLfed(t, dir, tc.args...)
		var failure struct{ Error struct{ Code clierr.Code } }
		if code != tc.code || out != "" || json.Unmarshal([]byte(stderr), &failure) != nil || failure.Error.Code != tc.kind {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", tc.args, code, out, stderr)
		}
	}
}

func TestVersionFlagMatchesVersionCommand(t *testing.T) {
	ff, flag, _ := newFactory()
	if err := Run(context.Background(), ff, []string{"--version"}); err != nil {
		t.Fatal(err)
	}
	cf, cmd, _ := newFactory()
	if err := Run(context.Background(), cf, []string{"version"}); err != nil {
		t.Fatal(err)
	}
	if flag.String() != cmd.String() || !strings.HasPrefix(flag.String(), "lfed 0.1.0 (") || !strings.Contains(flag.String(), runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("--version %q, version %q", flag.String(), cmd.String())
	}
}

func TestJQFiltersCoreCommandOutput(t *testing.T) {
	f, out, _ := newFactory()
	if err := Run(context.Background(), f, []string{"context", "list", "--jq", ".[].name"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "dev\nstaging\nprod\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestContextCommandsHonourJSON(t *testing.T) {
	t.Setenv("LFED_CONFIG_DIR", t.TempDir())
	dev, err := contexts.Lookup("dev")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		args   []string
		want   string
		errOut string
	}{
		{name: "current table", args: []string{"context", "current"}, want: "dev\n"},
		{name: "current json", args: []string{"context", "current", "--json"}, want: "{\n  \"name\": \"dev\"\n}\n"},
		{name: "current jq", args: []string{"context", "current", "--jq", ".name"}, want: "dev\n"},
		{name: "use table", args: []string{"context", "use", "staging"}, want: "", errOut: "switched to context staging\n"},
		{name: "use quiet", args: []string{"context", "use", "staging", "-q"}, want: ""},
		{name: "use quiet and verbose", args: []string{"context", "use", "staging", "-q", "-v"}, want: "", errOut: "switched to context staging\n"},
		{name: "use json", args: []string{"--json", "context", "use", "prod"}, want: "{\n  \"current_context\": \"prod\"\n}\n"},
		{name: "use jq", args: []string{"context", "use", "dev", "--jq", ".current_context"}, want: "dev\n"},
		{name: "list piped", args: []string{"context", "list"}, want: "*\tdev\thttps://api.dev.ed.linuxfoundation.org\n-\tstaging\thttps://api.staging.ed.linuxfoundation.org\n-\tprod\thttps://api.ed.linuxfoundation.org\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, out, errOut := newFactory()
			f.Config = config.Load
			f.Context = func() (contexts.Context, error) { return dev, nil }
			if err := Run(context.Background(), f, tc.args); err != nil {
				t.Fatalf("%v: %s", err, errOut.String())
			}
			if out.String() != tc.want {
				t.Errorf("stdout = %q, want %q", out.String(), tc.want)
			}
			if errOut.String() != tc.errOut {
				t.Errorf("stderr = %q, want %q", errOut.String(), tc.errOut)
			}
		})
	}
}

func TestHelpListsPlugins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writePlugin(t, dir, "placement", "Manage placement reference data", "")

	f, out, _ := newFactory()
	if err := Run(context.Background(), f, []string{"--help"}); err != nil {
		t.Fatal(err)
	}
	help := out.String()
	cmds := strings.Index(help, "Available Commands:")
	plugins := strings.Index(help, "Plugins:\n  placement")
	flags := strings.Index(help, "Flags:")
	if cmds < 0 || plugins < 0 || flags < 0 || !(cmds < plugins && plugins < flags) {
		t.Fatalf("help sections out of order or missing:\n%s", help)
	}
	for _, want := range []string{
		"Manage placement reference data",
		"  help        Show help for a command or a help topic\n",
		"  lfed help exit-codes ",
		"Report a bug: " + IssuesURL + "\n",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	for _, cobraDefault := range []string{"help for lfed", "version for lfed", "Help about any command", "Additional Commands:", "lfed [flags]"} {
		if strings.Contains(help, cobraDefault) {
			t.Errorf("help holds the cobra default text %q:\n%s", cobraDefault, help)
		}
	}

	f, out, _ = newFactory()
	if err := Run(context.Background(), f, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != help {
		t.Errorf("bare lfed differs from --help:\n%s", out.String())
	}

	f, out, _ = newFactory()
	if err := Run(context.Background(), f, []string{"context", "--help"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Plugins:") || !strings.Contains(out.String(), "Usage:\n  lfed context <command>\n") {
		t.Errorf("group help lists plugins, or its usage line is wrong:\n%s", out.String())
	}
}

// A program learns the commands, the flags and the exit codes from one
// call. The document comes from the same tree as the help text.
func TestHelpJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LFED_PLUGIN_DIR", dir)
	writePlugin(t, dir, "placement", "Manage placement reference data", "")

	type node struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Kind     string `json:"kind"`
		Args     string `json:"args"`
		Commands []node `json:"commands"`
		Flags    []struct {
			Name, Shorthand, Type string
		} `json:"flags"`
		GlobalFlags []struct{ Name string } `json:"global_flags"`
		Version     string                  `json:"version"`
		ExitCodes   []clierr.Entry          `json:"exit_codes"`
	}
	find := func(n node, name string) node {
		for _, c := range n.Commands {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("%s has no command %q", n.Path, name)
		return node{}
	}

	var doc node
	f, out, _ := newFactory()
	if err := Run(context.Background(), f, []string{"help", "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, out.String())
	}
	if doc.Name != "lfed" || doc.Kind != "group" || doc.Version != "0.1.0" || len(doc.ExitCodes) != len(clierr.Table) {
		t.Errorf("root = %+v", doc)
	}
	if got := find(doc, "placement"); got.Kind != "plugin" {
		t.Errorf("plugin kind = %q", got.Kind)
	}
	if got := find(doc, "exit-codes"); got.Kind != "topic" {
		t.Errorf("topic kind = %q", got.Kind)
	}
	install := find(find(doc, "plugin"), "install")
	if install.Path != "lfed plugin install" || install.Kind != "command" || install.Args != "<plugin>..." {
		t.Errorf("install = %+v", install)
	}
	var verbose bool
	for _, fl := range doc.Flags {
		verbose = verbose || (fl.Name == "verbose" && fl.Shorthand == "v" && fl.Type == "bool")
	}
	if !verbose {
		t.Errorf("root flags lack --verbose/-v: %+v", doc.Flags)
	}

	// "--help --json" on a command prints that command, with the flags
	// that it inherits.
	var sub node
	f, out, _ = newFactory()
	if err := Run(context.Background(), f, []string{"plugin", "install", "--help", "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &sub); err != nil {
		t.Fatalf("%v:\n%s", err, out.String())
	}
	if sub.Path != "lfed plugin install" || len(sub.GlobalFlags) == 0 || sub.Version != "" {
		t.Errorf("plugin install --help --json = %+v", sub)
	}
}
