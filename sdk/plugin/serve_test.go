package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/config"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
	"go.ed.linuxfoundation.org/lfed/sdk/output"
)

func tree() *cobra.Command {
	root := &cobra.Command{Use: "lfed-demo"}
	targets := &cobra.Command{Use: "targets", Short: "Targets"}
	targets.AddCommand(
		&cobra.Command{Use: "list", Short: "List targets", RunE: func(*cobra.Command, []string) error { return nil }},
		&cobra.Command{Use: "secret", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }},
	)
	root.AddCommand(targets, &cobra.Command{Use: "capabilities", Short: "Caps", RunE: func(*cobra.Command, []string) error { return nil }})
	return root
}

func TestMetadataPrintsManifest(t *testing.T) {
	root := tree()
	var out bytes.Buffer
	root.SetOut(&out)
	in := Manifest{Name: "demo", Version: "0.1.0", RequiresLfed: ">=0.1.0 <1", Summary: "Demo"}
	if code := run(context.Background(), root, in, []string{"__metadata"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var m Manifest
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	in.SchemaVersion = ManifestSchemaVersion
	if !reflect.DeepEqual(m, in) {
		t.Errorf("manifest %+v, want %+v", m, in)
	}
	for _, key := range []string{"commands", "sdk_version", "prerequisites"} {
		if strings.Contains(out.String(), key) {
			t.Errorf("manifest leaks %q:\n%s", key, out.String())
		}
	}
}

func TestPreparePersistentFlags(t *testing.T) {
	root := tree()
	Prepare(root, Manifest{Name: "demo"})
	for _, name := range []string{"json", "jq", "quiet", "verbose", "no-color"} {
		f := root.PersistentFlags().Lookup(name)
		if f == nil {
			t.Errorf("flag %q missing", name)
		} else if f.Shorthand != "" {
			t.Errorf("flag %q has the short form -%s; a plugin command owns the short forms", name, f.Shorthand)
		}
	}
	for _, name := range []string{"output", "context", "yes", "insecure-storage"} {
		if root.PersistentFlags().Lookup(name) != nil {
			t.Errorf("flag %q should not exist", name)
		}
	}
}

func TestPrepareKeepsPluginFlags(t *testing.T) {
	root := tree()
	root.PersistentFlags().String("jq", ".custom", "custom")
	Prepare(root, Manifest{Name: "demo"})
	if got := root.PersistentFlags().Lookup("jq").DefValue; got != ".custom" {
		t.Errorf("jq default %q", got)
	}
}

// A plugin command MAY use -q and -v: Prepare registers the long forms only.
func TestPluginCommandKeepsShortFlags(t *testing.T) {
	root := tree()
	var quality string
	root.AddCommand(&cobra.Command{Use: "init", RunE: func(*cobra.Command, []string) error { return nil }})
	init, _, _ := root.Find([]string{"init"})
	init.Flags().StringVarP(&quality, "quality", "q", "", "quality")
	init.Flags().BoolP("volumes", "v", false, "volumes")
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"init", "-q", "prod", "-v"}); code != 0 || quality != "prod" {
		t.Fatalf("exit %d quality %q", code, quality)
	}
}

func TestUsageErrorsExit2(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"unknown flag":            {[]string{"targets", "list", "--bogus"}, "unknown flag: --bogus"},
		"unknown command":         {[]string{"nosuch"}, `unknown command "nosuch" for "lfed`},
		"unknown nested command":  {[]string{"targets", "lst"}, `did you mean "list"?`},
		"extra argument on a cmd": {[]string{"__metadata", "x"}, `unexpected argument "x"`},
	} {
		for _, reexec := range []string{"", "/usr/local/bin/lfed"} {
			t.Run(name, func(t *testing.T) {
				t.Setenv("LFED_REEXEC", reexec)
				root := tree()
				var errOut bytes.Buffer
				root.SetErr(&errOut)
				code := run(context.Background(), root, Manifest{Name: "demo"}, tc.args)
				if code != 2 || !strings.Contains(errOut.String(), tc.want) || !strings.Contains(errOut.String(), "\nrun: lfed") {
					t.Fatalf("LFED_REEXEC=%q: exit %d stderr %q", reexec, code, errOut.String())
				}
			})
		}
	}
}

func TestGroupWithoutArgumentPrintsHelpAndExits0(t *testing.T) {
	root := tree()
	var out bytes.Buffer
	root.SetOut(&out)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"targets"}); code != 0 || !strings.Contains(out.String(), "List targets") {
		t.Fatalf("exit %d stdout %q", code, out.String())
	}
}

func TestErrorCodeSetsExitCodeAndJSONForm(t *testing.T) {
	failing := func() *cobra.Command {
		root := tree()
		root.AddCommand(&cobra.Command{Use: "get", RunE: func(*cobra.Command, []string) error {
			return clierr.New(clierr.NotFound, "no target x").WithRun("lfed demo targets list")
		}})
		return root
	}
	root := failing()
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"get"}); code != 4 || errOut.String() != "lfed-demo: no target x\nrun: lfed demo targets list\n" {
		t.Fatalf("plain: exit %d stderr %q", code, errOut.String())
	}
	root = failing()
	errOut.Reset()
	root.SetErr(&errOut)
	want := `{"error":{"code":"NOT_FOUND","exit_code":4,"message":"no target x","run":"lfed demo targets list","retryable":false}}` + "\n"
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"get", "--json"}); code != 4 || errOut.String() != want {
		t.Fatalf("json: exit %d stderr %q", code, errOut.String())
	}
}

func TestCanceledRunExits130(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := tree()
	root.SetErr(&bytes.Buffer{})
	root.AddCommand(&cobra.Command{Use: "wait", RunE: func(cmd *cobra.Command, _ []string) error {
		<-cmd.Context().Done()
		return cmd.Context().Err()
	}})
	if code := run(ctx, root, Manifest{Name: "demo"}, []string{"wait"}); code != 130 {
		t.Fatalf("exit %d, want 130", code)
	}
}

func TestJSONFlagDefaultsFromEnv(t *testing.T) {
	t.Setenv("LFED_OUTPUT", "json")
	var seen output.Printer
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe"}); code != 0 || seen.Mode != output.JSON {
		t.Fatalf("env default: exit %d mode %q", code, seen.Mode)
	}
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe", "--json=false"}); code != 0 || seen.Mode != output.Table {
		t.Fatalf("flag override: exit %d mode %q", code, seen.Mode)
	}
	t.Setenv("LFED_OUTPUT", "table")
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe", "--json"}); code != 0 || seen.Mode != output.JSON {
		t.Fatalf("flag: exit %d mode %q", code, seen.Mode)
	}
}

// An lfed before 0.5 can send "yaml". The plugin then prints a table.
func TestUnknownOutputEnvFallsBackToTable(t *testing.T) {
	t.Setenv("LFED_OUTPUT", "yaml")
	var seen output.Printer
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe"}); code != 0 || seen.Mode != output.Table {
		t.Fatalf("exit %d mode %q", code, seen.Mode)
	}
}

func TestPrinterJQImpliesJSON(t *testing.T) {
	t.Setenv("LFED_JQ", "")
	var seen output.Printer
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe", "--jq", ".x"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if seen.Mode != output.JSON || seen.JQ != ".x" {
		t.Fatalf("printer %+v", seen)
	}

	t.Setenv("LFED_JQ", ".env")
	if code := run(context.Background(), probeTree(&seen), Manifest{Name: "demo"}, []string{"probe"}); code != 0 {
		t.Fatalf("env: exit %d", code)
	}
	if seen.Mode != output.JSON || seen.JQ != ".env" {
		t.Fatalf("env printer %+v", seen)
	}
}

func TestPrinterWritesToCommandOut(t *testing.T) {
	var seen output.Printer
	root := probeTree(&seen)
	var out bytes.Buffer
	root.SetOut(&out)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"probe"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if seen.Out != &out || seen.TTY {
		t.Fatalf("printer out %T tty %v, want the command out and no terminal", seen.Out, seen.TTY)
	}
}

// The flags attach a per-invocation Runtime and IOStreams to the command
// context without mutating package-global state.
func TestQuietVerboseAndNoColorArePerInvocation(t *testing.T) {
	t.Setenv("LFED_QUIET", "")
	t.Setenv("LFED_DEBUG", "")
	unrelated := &iostreams.IOStreams{}
	unrelated.SetColorEnabled(true)
	for _, tc := range []struct {
		args                 string
		quiet, debug, colour bool
	}{
		{"", false, false, true},
		{"--quiet", true, false, true},
		{"--quiet --verbose", false, true, true},
		{"--no-color", false, false, false},
		// The flags of one run do not leak into the next.
		{"", false, false, true},
	} {
		var quiet, debug, colour bool
		ios := &iostreams.IOStreams{}
		ios.SetColorEnabled(true)
		root := tree()
		root.AddCommand(&cobra.Command{Use: "probe", RunE: func(cmd *cobra.Command, _ []string) error {
			rt, ok := config.RuntimeFromContext(cmd.Context())
			if !ok {
				t.Fatal("Runtime missing from command context")
			}
			cmdIOS := IOStreams(cmd)
			quiet, debug, colour = rt.IsQuiet(), rt.Debug(), cmdIOS.ColorEnabled()
			return nil
		}})
		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, append([]string{"probe"}, strings.Fields(tc.args)...))
		if code != 0 || quiet != tc.quiet || debug != tc.debug || colour != tc.colour {
			t.Errorf("%q: exit %d quiet %v debug %v colour %v, want %v %v %v", tc.args, code, quiet, debug, colour, tc.quiet, tc.debug, tc.colour)
		}
		if !unrelated.ColorEnabled() {
			t.Errorf("%q: --no-color leaked to unrelated IOStreams", tc.args)
		}
		if config.Debug() || config.Quiet() {
			t.Errorf("%q: flags leaked into process-global config state", tc.args)
		}
	}
	t.Setenv("LFED_QUIET", "1")
	if !config.Quiet() {
		t.Error("LFED_QUIET from lfed did not apply")
	}
}

func TestParallelInvocationsDoNotLeakFlags(t *testing.T) {
	cases := []struct {
		name           string
		args           []string
		wantDebug      bool
		wantQuiet      bool
		wantNoColor    bool
		wantStructured bool
	}{
		{"default", []string{"probe"}, false, false, false, false},
		{"verbose", []string{"probe", "--verbose"}, true, false, false, false},
		{"quiet", []string{"probe", "--quiet"}, false, true, false, false},
		{"verbose-overrides-quiet", []string{"probe", "--quiet", "--verbose"}, true, false, false, false},
		{"no-color", []string{"probe", "--no-color"}, false, false, true, false},
		{"json", []string{"probe", "--json"}, false, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 20 {
				ios := &iostreams.IOStreams{}
				ios.SetColorEnabled(true)
				var got config.Runtime
				var gotColor bool
				root := tree()
				root.AddCommand(&cobra.Command{Use: "probe", RunE: func(cmd *cobra.Command, _ []string) error {
					var ok bool
					got, ok = config.RuntimeFromContext(cmd.Context())
					if !ok {
						t.Error("Runtime missing from context")
					}
					gotColor = IOStreams(cmd).ColorEnabled()
					return nil
				}})
				ctx := iostreams.WithContext(context.Background(), ios)
				if code := run(ctx, root, Manifest{Name: "demo"}, tc.args); code != 0 {
					t.Fatalf("exit %d", code)
				}
				if got.Debug() != tc.wantDebug || got.IsQuiet() != tc.wantQuiet || got.NoColor != tc.wantNoColor || got.WantsJSON() != tc.wantStructured {
					t.Fatalf("got runtime %+v, want debug=%v quiet=%v noColor=%v json=%v", got, tc.wantDebug, tc.wantQuiet, tc.wantNoColor, tc.wantStructured)
				}
				if gotColor == tc.wantNoColor {
					t.Fatalf("ColorEnabled = %v, want %v", gotColor, !tc.wantNoColor)
				}
			}
		})
	}
}

func TestChildPersistentPreRunReceivesRuntime(t *testing.T) {
	var seenRootPre, seenChildPre, seenRun bool
	root := &cobra.Command{
		Use: "lfed-demo",
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			rt, ok := config.RuntimeFromContext(cmd.Context())
			seenRootPre = ok && rt.Debug()
			return nil
		},
	}
	root.AddCommand(
		&cobra.Command{Use: "a", RunE: func(*cobra.Command, []string) error { return nil }},
		&cobra.Command{
			Use: "b",
			PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
				rt, ok := config.RuntimeFromContext(cmd.Context())
				seenChildPre = ok && rt.Debug()
				return nil
			},
			RunE: func(cmd *cobra.Command, _ []string) error {
				rt, ok := config.RuntimeFromContext(cmd.Context())
				seenRun = ok && rt.Debug()
				return nil
			},
		},
	)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"a", "--verbose"}); code != 0 || !seenRootPre {
		t.Fatalf("root pre-run: exit %d seen=%v", code, seenRootPre)
	}
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"b", "--verbose"}); code != 0 || !seenChildPre || !seenRun {
		t.Fatalf("child pre-run: exit %d childPre=%v run=%v", code, seenChildPre, seenRun)
	}
}

// A mistake in --jq MUST NOT surface after the command changed something.
func TestBadJQIsAUsageErrorBeforeTheCommandWorks(t *testing.T) {
	var worked bool
	root := tree()
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	root.AddCommand(&cobra.Command{Use: "write", RunE: func(cmd *cobra.Command, _ []string) error {
		if _, err := Printer(cmd); err != nil {
			return err
		}
		worked = true
		return nil
	}})
	code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"write", "--jq", ".["})
	if code != 2 || worked || !strings.Contains(errOut.String(), `"code":"USAGE"`) || !strings.Contains(errOut.String(), `"run":"lfed-demo write --help"`) {
		t.Fatalf("exit %d, worked %v, stderr %q", code, worked, errOut.String())
	}
}

func TestRequiredFlagIsAUsageError(t *testing.T) {
	root := tree()
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	set := &cobra.Command{Use: "set", RunE: func(*cobra.Command, []string) error { return nil }}
	set.Flags().Int("replicas", 0, "replicas")
	_ = set.MarkFlagRequired("replicas")
	root.AddCommand(set)
	code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"set"})
	if want := "lfed-demo: required flag(s) \"replicas\" not set\nrun: lfed-demo set --help\n"; code != 2 || errOut.String() != want {
		t.Fatalf("exit %d, stderr %q, want %q", code, errOut.String(), want)
	}
}

// The help text and the JSON help describe the plugin, not the caller: a
// flag default MUST NOT follow LFED_OUTPUT.
func TestHelpJSONDoesNotFollowTheEnvironment(t *testing.T) {
	t.Setenv("LFED_OUTPUT", "json")
	root := tree()
	var out bytes.Buffer
	root.SetOut(&out)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"targets", "list", "--help"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var doc struct {
		Path        string `json:"path"`
		GlobalFlags []struct {
			Name, Default string
		} `json:"global_flags"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("lfed passed LFED_OUTPUT=json but the help is not JSON: %v\n%s", err, out.String())
	}
	if doc.Path != "lfed-demo targets list" {
		t.Errorf("path = %q", doc.Path)
	}
	for _, f := range doc.GlobalFlags {
		if f.Name == "json" && f.Default != "false" {
			t.Errorf("--json default = %q; it follows the environment", f.Default)
		}
	}
}

func TestHelpSubcommandHonorsOutputFlags(t *testing.T) {
	t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
	for _, verb := range [][]string{{"help", "targets", "list"}, {"targets", "list", "--help"}} {
		root := tree()
		var out, stderr bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&stderr)
		args := append(verb, "--jq", ".path")
		if code := run(context.Background(), root, Manifest{Name: "demo"}, args); code != 0 || out.String() != "lfed demo targets list\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), stderr.String())
		}
	}
}

// Under lfed the plugin root is not the cobra root. It keeps its help
// command and the positional part of its usage line.
func TestUnderLfedHelpCommandAndUsageLine(t *testing.T) {
	t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
	root := tree()
	var out bytes.Buffer
	root.SetOut(&out)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"help", "targets", "list"}); code != 0 || !strings.Contains(out.String(), "lfed demo targets list") {
		t.Fatalf("help targets list: exit %d stdout %q", code, out.String())
	}

	root = tree()
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"help", "nosuch"}); code != 2 || !strings.Contains(errOut.String(), `unknown help topic "nosuch"`) {
		t.Fatalf("help nosuch: exit %d stderr %q", code, errOut.String())
	}

	say := &cobra.Command{Use: "lfed-say [text...]", Args: cobra.ArbitraryArgs, RunE: func(*cobra.Command, []string) error { return nil }}
	out.Reset()
	say.SetOut(&out)
	if code := run(context.Background(), say, Manifest{Name: "say"}, []string{"--help"}); code != 0 || !strings.Contains(out.String(), "lfed say [text...] [flags]") {
		t.Fatalf("usage line lost the arguments: exit %d\n%s", code, out.String())
	}
}

// A command that calls os.Exit itself prints an error in the same form.
func TestFailPrintsAsServeDoes(t *testing.T) {
	t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
	var code int
	root := tree()
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	root.AddCommand(&cobra.Command{Use: "destroy", Run: func(cmd *cobra.Command, _ []string) {
		code = Fail(cmd, clierr.New(clierr.Usage, "confirmation required; pass --yes"))
	}})
	if exit := run(context.Background(), root, Manifest{Name: "demo"}, []string{"destroy"}); exit != 0 || code != 2 || errOut.String() != "lfed demo: confirmation required; pass --yes\n" {
		t.Fatalf("exit %d, Fail = %d, stderr %q", exit, code, errOut.String())
	}
}

func probeTree(seen *output.Printer) *cobra.Command {
	root := tree()
	root.SetErr(&bytes.Buffer{})
	root.AddCommand(&cobra.Command{Use: "probe", RunE: func(cmd *cobra.Command, _ []string) error {
		p, err := Printer(cmd)
		*seen = p
		return err
	}})
	return root
}

func TestRunPrintsPrefixedErrorAndExits1(t *testing.T) {
	root := tree()
	root.AddCommand(&cobra.Command{Use: "boom", RunE: func(*cobra.Command, []string) error { return context.DeadlineExceeded }})
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"boom"})
	if code != 1 || !strings.HasPrefix(errOut.String(), "lfed-demo: ") {
		t.Fatalf("exit %d stderr %q", code, errOut.String())
	}
}

func TestUnderLfedUsageAndErrorsReadLfedName(t *testing.T) {
	t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
	root := tree()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"targets", "list", "--help"}); code != 0 {
		t.Fatalf("help exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "lfed demo targets list") {
		t.Fatalf("usage does not read as typed:\n%s", out.String())
	}
	if strings.Contains(out.String(), "lfed-demo") {
		t.Fatalf("binary name leaked into help:\n%s", out.String())
	}

	root = tree()
	root.SetErr(&errOut)
	errOut.Reset()
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{"nosuch"}); code != 2 || !strings.HasPrefix(errOut.String(), "lfed demo: ") {
		t.Fatalf("exit %d stderr %q", code, errOut.String())
	}

	root = tree()
	out.Reset()
	root.SetOut(&out)
	if code := run(context.Background(), root, Manifest{Name: "demo"}, []string{cobra.ShellCompNoDescRequestCmd, "targets", ""}); code != 0 {
		t.Fatalf("completion exit %d", code)
	}
	if !strings.Contains(out.String(), "list") {
		t.Fatalf("completion lost the subtree:\n%s", out.String())
	}
}

func TestMetadataPrintsPrerequisites(t *testing.T) {
	root := tree()
	var out bytes.Buffer
	root.SetOut(&out)
	in := Manifest{Name: "demo", Version: "0.1.0", RequiresLfed: ">=0.1.0 <1", Summary: "Demo",
		Prerequisites: []Prerequisite{{Binary: "kubectl", Why: "talks to clusters", Install: "brew install kubectl"}, {Binary: "jq"}}}
	if code := run(context.Background(), root, in, []string{"__metadata"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var m Manifest
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	in.SchemaVersion = ManifestSchemaVersion
	if !reflect.DeepEqual(m, in) {
		t.Errorf("manifest %+v, want %+v", m, in)
	}
	if strings.Contains(out.String(), `"jq","why"`) {
		t.Errorf("empty why not omitted:\n%s", out.String())
	}
}

func panicTree() *cobra.Command {
	root := &cobra.Command{Use: "lfed-demo"}
	root.AddCommand(&cobra.Command{Use: "boom", RunE: func(*cobra.Command, []string) error { panic("kaboom") }})
	return root
}

func TestPanicPrintsCrashReportAndExits1(t *testing.T) {
	cases := map[string]struct {
		reexec, issues string
		args           []string
		debugEnv       string
		want, notWant  []string
	}{
		"standalone": {
			args: []string{"boom", "x"},
			want: []string{
				"lfed-demo: internal error: kaboom\n",
				"This is a bug in lfed-demo, not a mistake in the command.\n",
				"version: lfed-demo 0.1.0\n",
				"command: lfed-demo boom x\n",
				"Run the command again with --verbose for the stack trace.\n",
			},
			notWant: []string{"report:", "goroutine"},
		},
		"under lfed with issues url": {
			reexec: "/usr/local/bin/lfed", issues: "https://tracker.example/new",
			args: []string{"boom"},
			want: []string{
				"lfed demo: internal error: kaboom\n",
				"command: lfed demo boom\n",
				"report:  https://tracker.example/new\n",
			},
			notWant: []string{"demo demo", "goroutine"},
		},
		"verbose flag": {args: []string{"--verbose", "boom"}, want: []string{"goroutine"}, notWant: []string{"--verbose for the stack"}},
		"LFED_DEBUG":   {args: []string{"boom"}, debugEnv: "1", want: []string{"goroutine"}, notWant: []string{"--verbose for the stack"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("LFED_REEXEC", tc.reexec)
			t.Setenv("LFED_DEBUG", tc.debugEnv)
			root := panicTree()
			var errOut bytes.Buffer
			root.SetErr(&errOut)
			m := Manifest{Name: "demo", Version: "0.1.0", IssuesURL: tc.issues}
			if code := run(context.Background(), root, m, tc.args); code != clierr.ExitError {
				t.Fatalf("exit %d, want %d", code, clierr.ExitError)
			}
			for _, w := range tc.want {
				if !strings.Contains(errOut.String(), w) {
					t.Errorf("missing %q in:\n%s", w, errOut.String())
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(errOut.String(), w) {
					t.Errorf("unexpected %q in:\n%s", w, errOut.String())
				}
			}
		})
	}
}

type panickingFlag struct{}

func (panickingFlag) String() string   { return "" }
func (panickingFlag) Set(string) error { panic("early") }
func (panickingFlag) Type() string     { return "string" }

func TestVerboseDoesNotLeakIntoNextCrash(t *testing.T) {
	t.Setenv("LFED_DEBUG", "")
	m := Manifest{Name: "demo"}
	run(context.Background(), panicTree(), m, []string{"--verbose", "boom"})
	root := &cobra.Command{Use: "lfed-demo", RunE: func(*cobra.Command, []string) error { return nil }}
	root.Flags().Var(panickingFlag{}, "bad", "")
	var errOut bytes.Buffer
	root.SetErr(&errOut)
	if code := run(context.Background(), root, m, []string{"--bad", "x"}); code != clierr.ExitError {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(errOut.String(), "goroutine") || !strings.Contains(errOut.String(), "version: lfed-demo unknown\n") {
		t.Errorf("crash report:\n%s", errOut.String())
	}
}

func TestMetadataIssuesURL(t *testing.T) {
	for _, url := range []string{"", "https://tracker.example/new"} {
		root := tree()
		var out bytes.Buffer
		root.SetOut(&out)
		run(context.Background(), root, Manifest{Name: "demo", IssuesURL: url}, []string{"__metadata"})
		if got := strings.Contains(out.String(), `"issues_url"`); got != (url != "") {
			t.Errorf("issues_url %q: manifest %s", url, out.String())
		}
	}
}
