package plugin

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

func TestConfirm(t *testing.T) {
	tests := []struct {
		name       string
		yes        bool
		stdinTTY   bool
		stderrTTY  bool
		ci         string
		outputEnv  string
		jqEnv      string
		input      string
		wantErr    string
		wantCode   clierr.Code
		wantAbort  bool
		wantPrompt bool
	}{
		{name: "yes flag skips prompt", yes: true},
		{name: "non-tty requires --yes", wantErr: "confirmation required; pass --yes", wantCode: clierr.Usage},
		{name: "stdin tty without stderr tty requires --yes", stdinTTY: true, wantErr: "confirmation required; pass --yes", wantCode: clierr.Usage},
		{name: "CI requires --yes", stdinTTY: true, stderrTTY: true, ci: "1", wantErr: "confirmation required; pass --yes", wantCode: clierr.Usage},
		{name: "LFED_OUTPUT=json requires --yes", stdinTTY: true, stderrTTY: true, outputEnv: "json", wantErr: "confirmation required; pass --yes", wantCode: clierr.Usage},
		{name: "LFED_JQ requires --yes", stdinTTY: true, stderrTTY: true, jqEnv: ".id", wantErr: "confirmation required; pass --yes", wantCode: clierr.Usage},
		{name: "y accepts", stdinTTY: true, stderrTTY: true, input: "y\n", wantPrompt: true},
		{name: "YES accepts", stdinTTY: true, stderrTTY: true, input: " YES \n", wantPrompt: true},
		{name: "n aborts", stdinTTY: true, stderrTTY: true, input: "n\n", wantErr: "aborted", wantCode: clierr.General, wantAbort: true, wantPrompt: true},
		{name: "empty line aborts", stdinTTY: true, stderrTTY: true, input: "\n", wantErr: "aborted", wantCode: clierr.General, wantAbort: true, wantPrompt: true},
		{name: "EOF aborts", stdinTTY: true, stderrTTY: true, input: "", wantErr: "aborted", wantCode: clierr.General, wantAbort: true, wantPrompt: true},
		{name: "y without newline accepts", stdinTTY: true, stderrTTY: true, input: "y", wantPrompt: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI", tc.ci)
			t.Setenv("LFED_OUTPUT", tc.outputEnv)
			t.Setenv("LFED_JQ", tc.jqEnv)
			ios, in, out, errOut := iostreams.Test()
			ios.SetStdinTTY(tc.stdinTTY)
			ios.SetStderrTTY(tc.stderrTTY)
			in.WriteString(tc.input)
			err := Confirm(ios, tc.yes, "Delete target x?")
			if tc.wantErr == "" && err != nil {
				t.Fatalf("err %v", err)
			}
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("err %v, want %q", err, tc.wantErr)
				}
				if got := clierr.CodeOf(err); got != tc.wantCode {
					t.Fatalf("code %q, want %q", got, tc.wantCode)
				}
				if tc.wantAbort && !errors.Is(err, ErrAborted) {
					t.Fatalf("errors.Is(err, ErrAborted) = false for %v", err)
				}
			}
			if got := strings.Contains(errOut.String(), "Delete target x? [y/N]: "); got != tc.wantPrompt {
				t.Errorf("prompt on stderr = %v, want %v (%q)", got, tc.wantPrompt, errOut.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout must stay clean: %q", out.String())
			}
		})
	}
}

func TestConfirmCmdHonorsJSONFlagAndSharesStdinBuffer(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("LFED_OUTPUT", "")
	t.Setenv("LFED_JQ", "")

	newRoot := func(prompts int) *cobra.Command {
		var yes bool
		root := &cobra.Command{Use: "lfed-demo"}
		del := &cobra.Command{
			Use: "delete",
			RunE: func(cmd *cobra.Command, _ []string) error {
				for range prompts {
					if err := ConfirmCmd(cmd, yes, "Proceed?"); err != nil {
						return err
					}
				}
				return nil
			},
		}
		del.Flags().BoolVar(&yes, "yes", false, "skip prompt")
		root.AddCommand(del)
		return root
	}

	t.Run("json flag blocks interactive prompt even on TTY", func(t *testing.T) {
		ios, in, _, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("y\n")
		root := newRoot(1)
		root.SetErr(errOut)
		ctx := iostreams.WithContext(context.Background(), ios)
		code := run(ctx, root, Manifest{Name: "demo"}, []string{"delete", "--json"})
		if code != clierr.ExitUsage || !strings.Contains(errOut.String(), `"code":"USAGE"`) {
			t.Fatalf("exit %d stderr %q", code, errOut.String())
		}
	})

	t.Run("two sequential confirmations share one buffered reader", func(t *testing.T) {
		ios, in, _, errOut := iostreams.Test()
		ios.SetStdinTTY(true)
		ios.SetStderrTTY(true)
		in.WriteString("y\ny\n")
		root := newRoot(2)
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(errOut)
		ctx := iostreams.WithContext(context.Background(), ios)
		if code := run(ctx, root, Manifest{Name: "demo"}, []string{"delete"}); code != 0 {
			t.Fatalf("exit %d stderr %q", code, errOut.String())
		}
	})
}
