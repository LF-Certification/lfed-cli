package iostreams

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"testing"
)

func TestTestStreamsAreNonTTYNoColor(t *testing.T) {
	s, _, out, _ := Test()
	if s.IsStdinTTY() || s.IsStdoutTTY() || s.ColorEnabled() {
		t.Fatal("Test() streams must be non-TTY without color")
	}
	s.Out.Write([]byte("x"))
	if out.String() != "x" {
		t.Fatalf("out = %q", out.String())
	}
	s.SetStdinTTY(true)
	s.SetStdoutTTY(true)
	s.SetColorEnabled(true)
	if !s.IsStdinTTY() || !s.IsStdoutTTY() || !s.ColorEnabled() {
		t.Fatal("setters did not apply")
	}
}

func TestColorRulePrecedence(t *testing.T) {
	clear := func(t *testing.T) {
		for _, k := range []string{"NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE", "TERM"} {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	cases := []struct {
		name string
		env  map[string]string
		tty  bool
		want bool
	}{
		{"no color beats force", map[string]string{"NO_COLOR": "", "CLICOLOR_FORCE": "1"}, true, false},
		{"clicolor zero beats force", map[string]string{"CLICOLOR": "0", "CLICOLOR_FORCE": "1"}, true, false},
		{"force beats dumb term", map[string]string{"CLICOLOR_FORCE": "1", "TERM": "dumb"}, false, true},
		{"force zero is not force", map[string]string{"CLICOLOR_FORCE": "0", "TERM": "xterm"}, true, runtime.GOOS != "windows"},
		{"dumb term off", map[string]string{"TERM": "dumb"}, true, false},
		{"tty on", map[string]string{"TERM": "xterm"}, true, runtime.GOOS != "windows"},
		{"non tty off", map[string]string{"TERM": "xterm"}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clear(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if got := envColorEnabled(tc.tty); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestColorSchemeWrapsOnlyWhenEnabled(t *testing.T) {
	plain, _, _, _ := Test()
	off := plain.ColorScheme()
	if off.Red("a") != "a" || off.SuccessIcon() != "✓" || off.FailureIcon() != "X" || off.WarningIcon() != "!" {
		t.Fatal("disabled scheme must not add escapes")
	}
	plain.SetColorEnabled(true)
	on := plain.ColorScheme()
	if got := on.Bold("a"); got != "\x1b[1ma\x1b[0m" {
		t.Fatalf("bold = %q", got)
	}
	if got := on.Gray("a"); got != "\x1b[90ma\x1b[0m" {
		t.Fatalf("gray = %q", got)
	}
	if got := on.SuccessIcon(); got != "\x1b[32m✓\x1b[0m" {
		t.Fatalf("success = %q", got)
	}
}

func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Fatalf("%s reported as a terminal", os.DevNull)
	}
}

func TestColorFollowsEachStreamAndTheEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no colour on windows")
	}
	for _, k := range []string{"NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("TERM", "xterm")
	s := &IOStreams{stderrTTY: true}
	if s.ColorScheme().Red("a") != "a" {
		t.Fatal("stdout is not a terminal but its scheme colours")
	}
	if s.ErrColorScheme().Red("a") != "\x1b[31ma\x1b[0m" {
		t.Fatal("stderr is a terminal but its scheme does not colour")
	}
	t.Setenv("NO_COLOR", "1")
	if s.ErrColorScheme().Red("a") != "a" {
		t.Fatal("NO_COLOR set after construction did not apply")
	}
}

func TestInstanceSetNoColorIsIsolated(t *testing.T) {
	t.Parallel()
	a, _, _, _ := Test()
	b, _, _, _ := Test()
	a.SetColorEnabled(true)
	b.SetColorEnabled(true)
	a.SetNoColor(true)
	if a.ColorEnabled() {
		t.Fatal("instance SetNoColor(true) did not override SetColorEnabled(true)")
	}
	if !b.ColorEnabled() {
		t.Fatal("instance SetNoColor(true) leaked to another IOStreams")
	}
}

func TestContextRoundTrip(t *testing.T) {
	t.Parallel()
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("unexpected IOStreams on empty context")
	}
	s, _, _, _ := Test()
	got, ok := FromContext(WithContext(context.Background(), s))
	if !ok || got != s {
		t.Fatalf("got %v (%v), want %v", got, ok, s)
	}
}

func TestReadLinePreservesBufferedLines(t *testing.T) {
	t.Parallel()
	s, in, _, _ := Test()
	in.WriteString("first\nsecond\r\nthird")
	for _, want := range []string{"first", "second", "third"} {
		got, err := s.ReadLine()
		if err != nil || got != want {
			t.Fatalf("ReadLine() = %q, %v; want %q, nil", got, err, want)
		}
	}
	if got, err := s.ReadLine(); !errors.Is(err, io.EOF) || got != "" {
		t.Fatalf("after EOF: ReadLine() = %q, %v; want \"\", io.EOF", got, err)
	}
}

func TestCanPrompt(t *testing.T) {
	cases := []struct {
		name      string
		stdinTTY  bool
		stderrTTY bool
		ci        string
		want      bool
	}{
		{"both ttys no CI", true, true, "", true},
		{"stdin only", true, false, "", false},
		{"stderr only", false, true, "", false},
		{"neither tty", false, false, "", false},
		{"CI disables prompt", true, true, "true", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CI", tc.ci)
			s, _, _, _ := Test()
			s.SetStdinTTY(tc.stdinTTY)
			s.SetStderrTTY(tc.stderrTTY)
			if got := s.CanPrompt(); got != tc.want {
				t.Fatalf("CanPrompt() = %v, want %v", got, tc.want)
			}
		})
	}
}
