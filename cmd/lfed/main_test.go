package main

import (
	"bytes"
	"strings"
	"testing"
)

// A crash is a bug in lfed. The report MUST say so and MUST carry what a
// bug report needs: the version, the command and where to report it.
func TestReportCrash(t *testing.T) {
	var buf bytes.Buffer
	reportCrash(&buf, "index out of range", []string{"plugin", "list"}, false, []byte("goroutine 1 [running]:\n"))
	got := buf.String()
	for _, want := range []string{
		"lfed: internal error: index out of range\n",
		"This is a bug in lfed",
		"version: lfed ",
		"command: lfed plugin list\n",
		"report:  https://github.com/LF-Certification/lfed-cli/issues/new\n",
		"--verbose",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "goroutine 1") {
		t.Errorf("report holds the stack trace without --verbose:\n%s", got)
	}

	buf.Reset()
	reportCrash(&buf, "boom", nil, true, []byte("goroutine 1 [running]:\n"))
	if !strings.Contains(buf.String(), "goroutine 1 [running]:") {
		t.Errorf("--verbose report lacks the stack trace:\n%s", buf.String())
	}
}
