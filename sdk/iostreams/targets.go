package iostreams

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// maxStdinBytes caps how much stdin ReadArg and ReadArgs consume.
const maxStdinBytes int64 = 10 << 20

// ReadArg resolves a single target argument. Any value other than "-" is
// returned as is without touching stdin. For "-" it reads exactly one
// non-blank line from piped stdin, trimmed of surrounding whitespace.
// Usage errors cover a terminal stdin, empty input, more than one line, and
// input over 10 MiB.
func (s *IOStreams) ReadArg(arg string) (string, error) {
	if arg != "-" {
		return arg, nil
	}
	if s != nil && s.IsStdinTTY() {
		return "", clierr.New(clierr.Usage, "cannot read target from stdin: stdin is a terminal")
	}
	var target string
	found := false
	errMultiple := clierr.New(clierr.Usage, "expected a single target on stdin, got multiple lines")
	err := s.forEachStdinLine(func(line string) error {
		if found {
			return errMultiple
		}
		target, found = line, true
		return nil
	})
	if err != nil {
		return "", err
	}
	if !found {
		return "", clierr.New(clierr.Usage, "expected a target on stdin, got empty input")
	}
	return target, nil
}

// ReadArgs resolves target arguments for commands that accept many. With no
// arguments it reads one target per non-blank line of piped stdin. A single
// "-" among the arguments is replaced in place by those lines. Otherwise it
// returns a copy of args without touching stdin. On success, the returned
// slice is non-nil (empty []string{} when piped stdin yields no targets).
func (s *IOStreams) ReadArgs(args []string) ([]string, error) {
	dashes := 0
	for _, a := range args {
		if a == "-" {
			dashes++
		}
	}
	if dashes > 1 {
		return nil, clierr.New(clierr.Usage, `stdin "-" may only be specified once`)
	}
	if len(args) > 0 && dashes == 0 {
		return append([]string{}, args...), nil
	}
	if s != nil && s.IsStdinTTY() {
		if len(args) == 0 {
			return nil, clierr.New(clierr.Usage, "missing target; pass arguments or pipe targets on stdin")
		}
		return nil, clierr.New(clierr.Usage, "cannot read targets from stdin: stdin is a terminal")
	}
	stdin := []string{}
	if err := s.forEachStdinLine(func(line string) error {
		stdin = append(stdin, line)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return stdin, nil
	}
	out := make([]string, 0, len(args)-1+len(stdin))
	for _, a := range args {
		if a == "-" {
			out = append(out, stdin...)
		} else {
			out = append(out, a)
		}
	}
	return out, nil
}

// forEachStdinLine calls fn with each trimmed non-blank stdin line, stopping
// at the first error fn returns. It reads through s.bufferedIn() directly so
// unread lines stay buffered for later reads. Input past maxStdinBytes is a
// usage error; underlying reader failures stay general errors.
func (s *IOStreams) forEachStdinLine(fn func(string) error) error {
	if s == nil || s.In == nil {
		return nil
	}
	br := s.bufferedIn()
	var total int64
	var partial strings.Builder
	for {
		frag, err := br.ReadSlice('\n')
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
			return clierr.Wrap(clierr.General, err)
		}
		total += int64(len(frag))
		if total > maxStdinBytes {
			return clierr.Errorf(clierr.Usage, "stdin exceeds %d bytes", maxStdinBytes)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			partial.Write(frag)
			continue
		}
		var line string
		if partial.Len() > 0 {
			partial.Write(frag)
			line = partial.String()
			partial.Reset()
		} else {
			line = string(frag)
		}
		if t := strings.TrimSpace(line); t != "" {
			if ferr := fn(t); ferr != nil {
				return ferr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}
