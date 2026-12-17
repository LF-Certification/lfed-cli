package iostreams

import (
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// panicReader fails the test if anything reads from it.
type panicReader struct{ t *testing.T }

func (p panicReader) Read([]byte) (int, error) {
	p.t.Helper()
	p.t.Fatal("stdin must not be read")
	return 0, nil
}

// repeatReader yields its pattern forever.
type repeatReader struct {
	pattern []byte
	off     int
}

func (r *repeatReader) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = r.pattern[r.off%len(r.pattern)]
		r.off++
	}
	return len(b), nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	return 0, errors.New("disk on fire")
}

func streams(in io.Reader, tty bool) *IOStreams {
	s := &IOStreams{In: in}
	s.SetStdinTTY(tty)
	return s
}

func wantCode(t *testing.T, err error, code clierr.Code, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", code)
	}
	if got := clierr.CodeOf(err); got != code {
		t.Fatalf("code = %s, want %s (err %v)", got, code, err)
	}
	if msg != "" && !strings.Contains(err.Error(), msg) {
		t.Fatalf("err = %q, want it to contain %q", err, msg)
	}
}

func TestReadArgPassthrough(t *testing.T) {
	for _, arg := range []string{"hello", "", "-foo", "--", " - "} {
		for _, tty := range []bool{false, true} {
			got, err := streams(panicReader{t}, tty).ReadArg(arg)
			if err != nil || got != arg {
				t.Fatalf("ReadArg(%q) tty=%v = %q, %v", arg, tty, got, err)
			}
		}
	}
	var nilStreams *IOStreams
	if got, err := nilStreams.ReadArg("x"); err != nil || got != "x" {
		t.Fatalf("nil receiver = %q, %v", got, err)
	}
}

func TestReadArgDashOnTTY(t *testing.T) {
	_, err := streams(panicReader{t}, true).ReadArg("-")
	wantCode(t, err, clierr.Usage, "stdin is a terminal")
}

func TestReadArgDashPiped(t *testing.T) {
	cases := map[string]string{
		"lf":         "abc\n",
		"crlf":       "abc\r\n",
		"no newline": "abc",
		"whitespace": " \tabc \t\n",
		"blanks":     "\n  \n\tabc\n\r\n \n",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := streams(strings.NewReader(in), false).ReadArg("-")
			if err != nil || got != "abc" {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
	got, err := streams(strings.NewReader("-\n"), false).ReadArg("-")
	if err != nil || got != "-" {
		t.Fatalf("literal dash: got %q, %v", got, err)
	}
}

func TestReadArgEmpty(t *testing.T) {
	for _, in := range []string{"", "\n\n", " \t\r\n  "} {
		_, err := streams(strings.NewReader(in), false).ReadArg("-")
		wantCode(t, err, clierr.Usage, "empty input")
	}
	var nilStreams *IOStreams
	_, err := nilStreams.ReadArg("-")
	wantCode(t, err, clierr.Usage, "empty input")
	_, err = streams(nil, false).ReadArg("-")
	wantCode(t, err, clierr.Usage, "empty input")
}

func TestReadArgMultipleLines(t *testing.T) {
	s := streams(strings.NewReader("one\ntwo\nkeep me\n"), false)
	_, err := s.ReadArg("-")
	wantCode(t, err, clierr.Usage, "multiple lines")
	if got, err := s.ReadLine(); err != nil || got != "keep me" {
		t.Fatalf("after multiple-line ReadArg: ReadLine() = %q, %v; want %q, nil", got, err, "keep me")
	}

	_, err = streams(&repeatReader{pattern: []byte("x\n")}, false).ReadArg("-")
	wantCode(t, err, clierr.Usage, "multiple lines")
}

func TestReadArgLongLine(t *testing.T) {
	long := strings.Repeat("x", 10<<10)
	got, err := streams(strings.NewReader("  "+long+"  \r\n"), false).ReadArg("-")
	if err != nil || got != long {
		t.Fatalf("long line: len %d, %v; want %d, nil", len(got), err, len(long))
	}
}

func TestReadArgSizeLimit(t *testing.T) {
	exact := strings.Repeat("a", int(maxStdinBytes))
	got, err := streams(strings.NewReader(exact), false).ReadArg("-")
	if err != nil || len(got) != int(maxStdinBytes) {
		t.Fatalf("exact limit: len %d, %v", len(got), err)
	}
	_, err = streams(strings.NewReader(exact+"a"), false).ReadArg("-")
	wantCode(t, err, clierr.Usage, "stdin exceeds")

	blanks := strings.Repeat("\n", int(maxStdinBytes)+1)
	_, err = streams(strings.NewReader(blanks), false).ReadArg("-")
	wantCode(t, err, clierr.Usage, "stdin exceeds")
}

func TestReadArgIOError(t *testing.T) {
	_, err := streams(errReader{}, false).ReadArg("-")
	wantCode(t, err, clierr.General, "disk on fire")

	coded := clierr.New(clierr.Usage, "upstream usage")
	_, err = streams(errReader{err: coded}, false).ReadArg("-")
	wantCode(t, err, clierr.General, "upstream usage")
	if !errors.Is(err, coded) {
		t.Fatalf("errors.Is(err, coded) = false for %v", err)
	}
}

func TestReadArgAfterReadLine(t *testing.T) {
	s := streams(strings.NewReader("first\nsecond\n"), false)
	if line, err := s.ReadLine(); err != nil || line != "first" {
		t.Fatalf("ReadLine = %q, %v", line, err)
	}
	if got, err := s.ReadArg("-"); err != nil || got != "second" {
		t.Fatalf("ReadArg = %q, %v", got, err)
	}
}

func TestReadArgsPositional(t *testing.T) {
	args := []string{"a", "b"}
	for _, tty := range []bool{false, true} {
		got, err := streams(panicReader{t}, tty).ReadArgs(args)
		if err != nil || !reflect.DeepEqual(got, args) {
			t.Fatalf("tty=%v got %q, %v", tty, got, err)
		}
		got[0] = "mutated"
		if args[0] != "a" {
			t.Fatal("ReadArgs must return a copy")
		}
	}
}

func TestReadArgsTTY(t *testing.T) {
	_, err := streams(panicReader{t}, true).ReadArgs(nil)
	wantCode(t, err, clierr.Usage, "missing target")
	for _, args := range [][]string{{"-"}, {"a", "-"}} {
		_, err := streams(panicReader{t}, true).ReadArgs(args)
		wantCode(t, err, clierr.Usage, "stdin is a terminal")
	}
}

func TestReadArgsPiped(t *testing.T) {
	cases := []struct {
		name string
		args []string
		in   string
		want []string
	}{
		{"no args lf", nil, "a\nb\n", []string{"a", "b"}},
		{"no args crlf blanks", []string{}, "\r\n a \r\n\t\nb", []string{"a", "b"}},
		{"no args empty", nil, "", []string{}},
		{"no args blank only", nil, " \n\t\r\n", []string{}},
		{"dash", []string{"-"}, "x\ny\n", []string{"x", "y"}},
		{"dash empty", []string{"-"}, "", []string{}},
		{"mixed", []string{"a", "-", "b"}, "x\ny\n", []string{"a", "x", "y", "b"}},
		{"mixed empty", []string{"a", "-", "b"}, "\n", []string{"a", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := streams(strings.NewReader(tc.in), false).ReadArgs(tc.args)
			if err != nil || got == nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, %v; want %#v", got, err, tc.want)
			}
		})
	}
}

func TestReadArgsDuplicateDash(t *testing.T) {
	for _, args := range [][]string{{"-", "-"}, {"a", "-", "b", "-"}} {
		for _, tty := range []bool{false, true} {
			_, err := streams(panicReader{t}, tty).ReadArgs(args)
			wantCode(t, err, clierr.Usage, "only be specified once")
		}
	}
}

func TestReadArgsSizeLimit(t *testing.T) {
	line := strings.Repeat("a", 1023) + "\n"
	big := strings.Repeat(line, int(maxStdinBytes)/len(line)) + "b"
	_, err := streams(strings.NewReader(big), false).ReadArgs(nil)
	wantCode(t, err, clierr.Usage, "stdin exceeds")
}

func TestReadArgsLongLinesAndLiteralDash(t *testing.T) {
	long := strings.Repeat("z", 10<<10)
	got, err := streams(strings.NewReader(long+"\n-\n"), false).ReadArgs([]string{"-"})
	if err != nil || !reflect.DeepEqual(got, []string{long, "-"}) {
		t.Fatalf("got len=%d err=%v", len(got), err)
	}
}

func TestReadArgsIOError(t *testing.T) {
	_, err := streams(errReader{}, false).ReadArgs([]string{"-"})
	wantCode(t, err, clierr.General, "disk on fire")

	coded := clierr.New(clierr.Usage, "upstream usage")
	_, err = streams(errReader{err: coded}, false).ReadArgs([]string{"-"})
	wantCode(t, err, clierr.General, "upstream usage")
	if !errors.Is(err, coded) {
		t.Fatalf("errors.Is(err, coded) = false for %v", err)
	}
}

func TestReadArgsNilStreams(t *testing.T) {
	var nilStreams *IOStreams
	for _, s := range []*IOStreams{nilStreams, streams(nil, false)} {
		got, err := s.ReadArgs(nil)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v, %v", got, err)
		}
	}
}

func TestReadArgsAfterReadLine(t *testing.T) {
	s := streams(strings.NewReader("first\nsecond\nthird\n"), false)
	if line, err := s.ReadLine(); err != nil || line != "first" {
		t.Fatalf("ReadLine = %q, %v", line, err)
	}
	got, err := s.ReadArgs(nil)
	if err != nil || !reflect.DeepEqual(got, []string{"second", "third"}) {
		t.Fatalf("ReadArgs = %q, %v", got, err)
	}
}

func TestIsStdinTTYStructLiteralFallback(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := &IOStreams{In: f}
	if s.IsStdinTTY() {
		t.Fatal("devnull reported as stdin TTY")
	}
	s.SetStdinTTY(true)
	if !s.IsStdinTTY() {
		t.Fatal("SetStdinTTY(true) did not override")
	}
	s.SetStdinTTY(false)
	if s.IsStdinTTY() {
		t.Fatal("SetStdinTTY(false) did not override")
	}
}
