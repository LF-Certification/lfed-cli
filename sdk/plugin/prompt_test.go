package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

type failReader struct {
	read bool
}

func (f *failReader) Read([]byte) (int, error) {
	f.read = true
	return 0, errors.New("unexpected stdin read")
}

func newPromptTestTree(validateName func(string) error) (*cobra.Command, *string, *int) {
	var name string
	var count int
	var dryRun bool
	var noInput bool
	var tags []string

	root := &cobra.Command{Use: "lfed-demo"}
	create := &cobra.Command{
		Use:  "create [target]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := RequireFlags(cmd,
				RequiredFlag{Name: "name", Prompt: "Item name", Validate: validateName},
				RequiredFlag{Name: "count", Prompt: "Count"},
			); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(IOStreams(cmd).Out, "%s:%d\n", name, count)
			return nil
		},
	}
	create.Flags().StringVar(&name, "name", "", "Item name.")
	create.Flags().IntVar(&count, "count", 0, "Item count.")
	create.Flags().BoolVar(&dryRun, "dry-run", false, "Dry run.")
	create.Flags().BoolVar(&noInput, "no-input", false, "Disable prompts.")
	create.Flags().StringSliceVar(&tags, "tag", nil, "Tags.")
	root.AddCommand(create)
	return root, &name, &count
}

func TestRequireFlagsNonInteractiveNeverReadsStdin(t *testing.T) {
	cases := []struct {
		name      string
		stdinTTY  bool
		stderrTTY bool
		ci        string
		outputEnv string
		jqEnv     string
		args      []string
		wantMsg   string
		wantJSON  bool
	}{
		{
			name:    "neither tty",
			args:    []string{"create"},
			wantMsg: "missing required flags: --name, --count",
		},
		{
			name:     "stdin tty without stderr tty",
			stdinTTY: true,
			args:     []string{"create"},
			wantMsg:  "missing required flags: --name, --count",
		},
		{
			name:      "stderr tty without stdin tty",
			stderrTTY: true,
			args:      []string{"create", "--name", "alpha"},
			wantMsg:   "missing required flag: --count",
		},
		{
			name:      "CI=true blocks prompt",
			stdinTTY:  true,
			stderrTTY: true,
			ci:        "true",
			args:      []string{"create"},
			wantMsg:   "missing required flags: --name, --count",
		},
		{
			name:      "--json flag blocks prompt on TTY",
			stdinTTY:  true,
			stderrTTY: true,
			args:      []string{"create", "--json"},
			wantMsg:   "missing required flags: --name, --count",
			wantJSON:  true,
		},
		{
			name:      "--jq flag blocks prompt on TTY",
			stdinTTY:  true,
			stderrTTY: true,
			args:      []string{"create", "--name", "alpha", "--jq", ".name"},
			wantMsg:   "missing required flag: --count",
			wantJSON:  true,
		},
		{
			name:      "LFED_OUTPUT=json blocks prompt",
			stdinTTY:  true,
			stderrTTY: true,
			outputEnv: "json",
			args:      []string{"create"},
			wantMsg:   "missing required flags: --name, --count",
			wantJSON:  true,
		},
		{
			name:      "LFED_JQ blocks prompt",
			stdinTTY:  true,
			stderrTTY: true,
			jqEnv:     ".id",
			args:      []string{"create"},
			wantMsg:   "missing required flags: --name, --count",
			wantJSON:  true,
		},
		{
			name:      "--no-input blocks prompt on TTY",
			stdinTTY:  true,
			stderrTTY: true,
			args:      []string{"create", "--no-input"},
			wantMsg:   "missing required flags: --name, --count",
		},
		{
			name:    "blank string flag treated as missing",
			args:    []string{"create", "--name", "   ", "--count", "2"},
			wantMsg: "missing required flag: --name",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI", tc.ci)
			t.Setenv("LFED_OUTPUT", tc.outputEnv)
			t.Setenv("LFED_JQ", tc.jqEnv)
			t.Setenv("LFED_REEXEC", "")

			ios, _, out, errOut := iostreams.Test()
			fr := &failReader{}
			ios.In = fr
			ios.SetStdinTTY(tc.stdinTTY)
			ios.SetStderrTTY(tc.stderrTTY)

			root, _, _ := newPromptTestTree(nil)
			root.SetIn(fr)
			root.SetOut(out)
			root.SetErr(errOut)

			ctx := iostreams.WithContext(context.Background(), ios)
			code := run(ctx, root, Manifest{Name: "demo"}, tc.args)
			if code != clierr.ExitUsage {
				t.Fatalf("exit %d, want %d; stderr=%q", code, clierr.ExitUsage, errOut.String())
			}
			if fr.read {
				t.Fatal("non-interactive RequireFlags read from stdin")
			}
			if out.Len() != 0 {
				t.Fatalf("stdout not empty: %q", out.String())
			}
			if !strings.Contains(errOut.String(), tc.wantMsg) {
				t.Fatalf("stderr = %q, want substring %q", errOut.String(), tc.wantMsg)
			}
			if tc.wantJSON {
				if !strings.Contains(errOut.String(), `"code":"USAGE"`) || !strings.Contains(errOut.String(), `"run":"lfed-demo create --help"`) {
					t.Fatalf("stderr JSON envelope = %q", errOut.String())
				}
			} else if !strings.Contains(errOut.String(), "\nrun: lfed-demo create --help\n") {
				t.Fatalf("stderr missing help run hint: %q", errOut.String())
			}
		})
	}
}

func TestRequireFlagsInteractivePromptsAndReusableCommand(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("LFED_OUTPUT", "")
	t.Setenv("LFED_JQ", "")
	t.Setenv("LFED_REEXEC", "")

	t.Run("prompts only for missing flags and prints reusable command", func(t *testing.T) {
		t.Setenv("LFED_REEXEC", "/usr/local/bin/lfed")
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("5\n")

		root, name, count := newPromptTestTree(nil)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create", "prod", "--name", "my item", "--dry-run", "--tag", "a", "--tag", "b c"})
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		if *name != "my item" || *count != 5 {
			t.Fatalf("got name=%q count=%d, want \"my item\", 5", *name, *count)
		}
		if out.String() != "my item:5\n" {
			t.Fatalf("stdout = %q, want %q", out.String(), "my item:5\n")
		}
		wantStderr := "Count: run: lfed demo create prod --count 5 --dry-run --name 'my item' --tag a --tag 'b c'\n"
		if errOut.String() != wantStderr {
			t.Fatalf("stderr = %q, want %q", errOut.String(), wantStderr)
		}
	})

	t.Run("re-prompts on empty input, validator error, and type parse error", func(t *testing.T) {
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("\n   \nbad\nvalid'name\nnotanint\n7\n")

		validate := func(v string) error {
			if v == "bad" {
				return errors.New("reserved name")
			}
			return nil
		}
		root, name, count := newPromptTestTree(validate)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create"})
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		if *name != "valid'name" || *count != 7 {
			t.Fatalf("got name=%q count=%d", *name, *count)
		}
		if !strings.Contains(errOut.String(), "--name is required\n") {
			t.Errorf("stderr missing empty-input message: %q", errOut.String())
		}
		if !strings.Contains(errOut.String(), "invalid value for --name: reserved name\n") {
			t.Errorf("stderr missing validator message: %q", errOut.String())
		}
		if !strings.Contains(errOut.String(), `for "--count" flag:`) {
			t.Errorf("stderr missing int parse error: %q", errOut.String())
		}
		wantHint := "run: lfed-demo create --count 7 --name 'valid'\\''name'\n"
		if !strings.HasSuffix(errOut.String(), wantHint) {
			t.Errorf("stderr = %q, want suffix %q", errOut.String(), wantHint)
		}
	})

	t.Run("EOF aborts with ErrAborted without reusable command hint", func(t *testing.T) {
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("alpha\n")

		root, _, _ := newPromptTestTree(nil)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create"})
		if code != clierr.ExitError {
			t.Fatalf("exit %d, want %d; stderr=%q", code, clierr.ExitError, errOut.String())
		}
		if out.Len() != 0 {
			t.Fatalf("stdout not empty: %q", out.String())
		}
		if strings.Contains(errOut.String(), "run: ") {
			t.Fatalf("EOF must not print reusable command hint: %q", errOut.String())
		}
		if !strings.Contains(errOut.String(), "aborted") {
			t.Fatalf("stderr = %q, want aborted", errOut.String())
		}
	})

	t.Run("all flags already set does not prompt or print hint", func(t *testing.T) {
		ios, _, out, errOut := iostreams.Test()
		fr := &failReader{}
		ios.In = fr
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)

		root, _, _ := newPromptTestTree(nil)
		root.SetIn(fr)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create", "--name", "alpha", "--count", "0"})
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		if fr.read {
			t.Fatal("read stdin when all required flags were already set")
		}
		if errOut.Len() != 0 {
			t.Fatalf("stderr not empty: %q", errOut.String())
		}
		if out.String() != "alpha:0\n" {
			t.Fatalf("stdout = %q", out.String())
		}
	})

	t.Run("works in PreRunE alongside cobra MarkFlagRequired", func(t *testing.T) {
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("us-east\n")

		var region string
		root := &cobra.Command{Use: "lfed-demo"}
		deploy := &cobra.Command{
			Use: "deploy",
			PreRunE: func(cmd *cobra.Command, _ []string) error {
				return RequireFlags(cmd, RequiredFlag{Name: "region"})
			},
			RunE: func(cmd *cobra.Command, _ []string) error {
				_, _ = fmt.Fprintln(IOStreams(cmd).Out, region)
				return nil
			},
		}
		deploy.Flags().StringVar(&region, "region", "", "Deployment region.")
		_ = deploy.MarkFlagRequired("region")
		root.AddCommand(deploy)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		if code := run(ctx, root, Manifest{Name: "demo"}, []string{"deploy"}); code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		if out.String() != "us-east\n" {
			t.Fatalf("stdout = %q", out.String())
		}
		if want := "region: run: lfed-demo deploy --region us-east\n"; errOut.String() != want {
			t.Fatalf("stderr = %q, want %q", errOut.String(), want)
		}
	})

	t.Run("CLI-supplied invalid value fails with usage error before prompting", func(t *testing.T) {
		ios, _, out, errOut := iostreams.Test()
		fr := &failReader{}
		ios.In = fr
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)

		validate := func(v string) error {
			if v == "bad" {
				return errors.New("reserved name")
			}
			return nil
		}
		root, _, _ := newPromptTestTree(validate)
		root.SetIn(fr)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create", "--name", "bad"})
		if code != clierr.ExitUsage {
			t.Fatalf("exit %d, want %d; stderr=%q", code, clierr.ExitUsage, errOut.String())
		}
		if fr.read {
			t.Fatal("read stdin when CLI-supplied flag failed validation")
		}
		if !strings.Contains(errOut.String(), "invalid value for --name: reserved name") {
			t.Fatalf("stderr = %q", errOut.String())
		}
	})

	t.Run("dash-prefixed value and positional arg are quoted safely", func(t *testing.T) {
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("-weird\n-3\n")

		root, _, _ := newPromptTestTree(nil)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create", "--", "-arg"})
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		wantHint := "run: lfed-demo create --count=-3 --name=-weird -- -arg\n"
		if !strings.HasSuffix(errOut.String(), wantHint) {
			t.Fatalf("stderr = %q, want suffix %q", errOut.String(), wantHint)
		}
	})

	t.Run("positional dash stdin does not add unnecessary double-dash", func(t *testing.T) {
		ios, in, out, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("alpha\n1\n")

		root, _, _ := newPromptTestTree(nil)
		root.SetOut(out)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"create", "-"})
		if code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		wantHint := "run: lfed-demo create - --count 1 --name alpha\n"
		if !strings.HasSuffix(errOut.String(), wantHint) {
			t.Fatalf("stderr = %q, want suffix %q", errOut.String(), wantHint)
		}
	})

	t.Run("Validate runs per element on both CLI and prompted slice flags", func(t *testing.T) {
		validateTag := func(v string) error {
			if v == "bad" {
				return errors.New("disallowed tag")
			}
			return nil
		}
		buildTree := func() (*cobra.Command, *[]string) {
			var tags []string
			root := &cobra.Command{Use: "lfed-demo"}
			c := &cobra.Command{
				Use: "tag",
				RunE: func(cmd *cobra.Command, _ []string) error {
					return RequireFlags(cmd, RequiredFlag{Name: "tag", Prompt: "Tags", Validate: validateTag})
				},
			}
			c.Flags().StringSliceVar(&tags, "tag", nil, "Tags.")
			root.AddCommand(c)
			return root, &tags
		}

		// CLI-supplied valid slice passes element validation.
		ios, _, _, errOut := iostreams.Test()
		root, tags := buildTree()
		root.SetErr(errOut)
		ctx := iostreams.WithContext(context.Background(), ios)
		if code := run(ctx, root, Manifest{Name: "demo"}, []string{"tag", "--tag", "a", "--tag", "b"}); code != 0 {
			t.Fatalf("valid CLI slice: exit %d stderr=%q", code, errOut.String())
		}
		if len(*tags) != 2 || (*tags)[0] != "a" || (*tags)[1] != "b" {
			t.Fatalf("valid CLI slice tags = %v", *tags)
		}

		// CLI-supplied slice containing invalid element fails with exit 2.
		ios, _, _, errOut = iostreams.Test()
		root, _ = buildTree()
		root.SetErr(errOut)
		ctx = iostreams.WithContext(context.Background(), ios)
		if code := run(ctx, root, Manifest{Name: "demo"}, []string{"tag", "--tag", "a", "--tag", "bad"}); code != clierr.ExitUsage {
			t.Fatalf("invalid CLI slice: exit %d stderr=%q", code, errOut.String())
		}
		if !strings.Contains(errOut.String(), "invalid value for --tag: disallowed tag") {
			t.Fatalf("invalid CLI slice stderr = %q", errOut.String())
		}

		// Interactive slice re-prompts on invalid element and restores clean slice.
		ios, in, _, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("a,bad\nx,y\n")
		root, tags = buildTree()
		root.SetErr(errOut)
		ctx = iostreams.WithContext(context.Background(), ios)
		if code := run(ctx, root, Manifest{Name: "demo"}, []string{"tag"}); code != 0 {
			t.Fatalf("interactive slice: exit %d stderr=%q", code, errOut.String())
		}
		if len(*tags) != 2 || (*tags)[0] != "x" || (*tags)[1] != "y" {
			t.Fatalf("interactive slice tags = %v, want [x y]", *tags)
		}
		if !strings.Contains(errOut.String(), "invalid value for --tag: disallowed tag\n") {
			t.Fatalf("interactive slice stderr missing validation error: %q", errOut.String())
		}
	})

	t.Run("reusable command formats count, map, array, inherited, and explicit false flags", func(t *testing.T) {
		t.Setenv("LFED_OUTPUT", "json")
		ios, in, _, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("alpha\n")

		var name string
		var level int
		var labels map[string]string
		var weights map[string]int
		var items []string
		var noInput bool

		root := &cobra.Command{Use: "lfed-demo"}
		c := &cobra.Command{
			Use: "deploy",
			RunE: func(cmd *cobra.Command, _ []string) error {
				return RequireFlags(cmd, RequiredFlag{Name: "name", Prompt: "Name"})
			},
		}
		c.Flags().StringVar(&name, "name", "", "Name.")
		c.Flags().CountVarP(&level, "level", "l", "Level.")
		c.Flags().StringToStringVar(&labels, "labels", nil, "Labels.")
		c.Flags().StringToIntVar(&weights, "weights", nil, "Weights.")
		c.Flags().StringArrayVar(&items, "item", nil, "Items.")
		c.Flags().BoolVar(&noInput, "no-input", false, "No input.")
		root.AddCommand(c)
		root.SetErr(errOut)

		ctx := iostreams.WithContext(context.Background(), ios)
		args := []string{
			"deploy",
			"--json=false",
			"--no-input=false",
			"--verbose",
			"-lll",
			"--labels", "env=prod,tier=web",
			"--weights", "a=1",
			"--item", "one,two",
		}
		if code := run(ctx, root, Manifest{Name: "demo"}, args); code != 0 {
			t.Fatalf("exit %d, stderr=%q", code, errOut.String())
		}
		wantHint := "run: lfed-demo deploy --item one,two --json=false --labels env=prod,tier=web --level=3 --name alpha --no-input=false --verbose --weights a=1\n"
		if !strings.HasSuffix(errOut.String(), wantHint) {
			t.Fatalf("stderr = %q, want suffix %q", errOut.String(), wantHint)
		}

		// Round-trip the emitted flags back through pflag to verify they replay cleanly.
		var reName string
		var reLevel int
		var reLabels map[string]string
		var reWeights map[string]int
		var reItems []string
		var reNoInput bool
		replay := &cobra.Command{Use: "lfed-demo"}
		rc := &cobra.Command{Use: "deploy", RunE: func(*cobra.Command, []string) error { return nil }}
		rc.Flags().StringVar(&reName, "name", "", "")
		rc.Flags().CountVarP(&reLevel, "level", "l", "")
		rc.Flags().StringToStringVar(&reLabels, "labels", nil, "")
		rc.Flags().StringToIntVar(&reWeights, "weights", nil, "")
		rc.Flags().StringArrayVar(&reItems, "item", nil, "")
		rc.Flags().BoolVar(&reNoInput, "no-input", false, "")
		replay.AddCommand(rc)
		hintArgs := strings.Fields(strings.TrimPrefix(strings.TrimSpace(wantHint), "run: lfed-demo "))
		if code := run(context.Background(), replay, Manifest{Name: "demo"}, hintArgs); code != 0 {
			t.Fatalf("replay failed: exit %d args=%v", code, hintArgs)
		}
		if reName != "alpha" || reLevel != 3 || reLabels["env"] != "prod" || reLabels["tier"] != "web" || reWeights["a"] != 1 || len(reItems) != 1 || reItems[0] != "one,two" || reNoInput {
			t.Fatalf("replay mismatch: name=%q level=%d labels=%v weights=%v items=%v noInput=%v", reName, reLevel, reLabels, reWeights, reItems, reNoInput)
		}
	})

	t.Run("non-EOF read error is returned directly", func(t *testing.T) {
		ios, _, _, errOut := iostreams.Test()
		ios.In = &failReader{}
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)

		cmd := &cobra.Command{Use: "test"}
		cmd.Flags().String("name", "", "")
		cmd.SetContext(iostreams.WithContext(context.Background(), ios))
		cmd.SetErr(errOut)

		err := RequireFlags(cmd, RequiredFlag{Name: "name"})
		if err == nil || errors.Is(err, ErrAborted) || !strings.Contains(err.Error(), "unexpected stdin read") {
			t.Fatalf("err = %v, want underlying read error", err)
		}
	})
}

func TestRequireFlagsBoundaryErrors(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("LFED_OUTPUT", "")
	t.Setenv("LFED_JQ", "")
	t.Setenv("LFED_REEXEC", "")

	if err := RequireFlags(nil, RequiredFlag{Name: "x"}); err == nil {
		t.Fatal("expected error for nil command")
	}
	cmd := &cobra.Command{Use: "test"}
	if err := RequireFlags(cmd); err != nil {
		t.Fatalf("empty flags returned %v", err)
	}
	if err := RequireFlags(cmd, RequiredFlag{Name: ""}); err == nil {
		t.Fatal("expected error for empty flag name")
	}
	if err := RequireFlags(cmd, RequiredFlag{Name: "missing"}); err == nil {
		t.Fatal("expected error for unregistered flag")
	}
	cmd.Flags().String("name", "", "")
	ios, in, _, errOut := iostreams.Test()
	ios.SetStdinTTY(true)
	ios.SetStderrTTY(true)
	cmd.SetContext(iostreams.WithContext(context.Background(), ios))
	cmd.SetErr(errOut)
	in.Reset()
	if err := RequireFlags(cmd, RequiredFlag{Name: "name"}); !errors.Is(err, ErrAborted) {
		t.Fatalf("EOF err = %v, want ErrAborted", err)
	}
}

func TestConfirmCmdHonorsNoInputFlag(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("LFED_OUTPUT", "")
	t.Setenv("LFED_JQ", "")

	var yes, noInput bool
	root := &cobra.Command{Use: "lfed-demo"}
	del := &cobra.Command{
		Use: "delete",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ConfirmCmd(cmd, yes, "Delete?")
		},
	}
	del.Flags().BoolVar(&yes, "yes", false, "skip prompt")
	del.Flags().BoolVar(&noInput, "no-input", false, "disable prompt")
	root.AddCommand(del)

	ios, _, _, errOut := iostreams.Test()
	fr := &failReader{}
	ios.In = fr
	ios.SetStdinTTY(true)
	ios.SetStderrTTY(true)
	root.SetIn(fr)
	root.SetErr(errOut)

	ctx := iostreams.WithContext(context.Background(), ios)
	code := run(ctx, root, Manifest{Name: "demo"}, []string{"delete", "--no-input"})
	if code != clierr.ExitUsage || fr.read {
		t.Fatalf("exit %d read=%v stderr=%q", code, fr.read, errOut.String())
	}
}
