package clierr

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func TestExitCodeFollowsTheCode(t *testing.T) {
	for code, want := range map[Code]int{
		General: 1, Usage: 2, AuthRequired: 3, NotFound: 4, Conflict: 5, Untrusted: 6, Code("OTHER"): 1,
	} {
		if got := ExitCode(New(code, "x")); got != want {
			t.Errorf("%s exits %d, want %d", code, got, want)
		}
		if want != 1 && CodeForExit(want) != code {
			t.Errorf("exit %d maps to %s, want %s", want, CodeForExit(want), code)
		}
	}
	if ExitCode(nil) != 0 || ExitCode(errors.New("plain")) != 1 {
		t.Error("nil MUST exit 0 and an error without a code MUST exit 1")
	}
	if CodeForExit(130) != General || CodeForExit(42) != General {
		t.Error("an exit code without an error form MUST map to ERROR")
	}
}

func TestCodeAndRunSurviveWrapping(t *testing.T) {
	inner := New(AuthRequired, "not logged in").WithRun("lfed auth login")
	err := fmt.Errorf("list targets: %w", inner)
	if CodeOf(err) != AuthRequired || RunOf(err) != "lfed auth login" {
		t.Fatalf("code %s run %q", CodeOf(err), RunOf(err))
	}
}

func TestJoinedErrorsAgreeOrExit1(t *testing.T) {
	a, b := New(NotFound, "a"), New(NotFound, "b")
	if got := CodeOf(errors.Join(a, b)); got != NotFound {
		t.Errorf("same codes: %s", got)
	}
	if got := CodeOf(errors.Join(a, errors.New("network"))); got != General {
		t.Errorf("mixed codes: %s; a mixed result MUST NOT report one class", got)
	}
}

func TestPrintForms(t *testing.T) {
	err := New(NotFound, `plugin "x" is not installed`).WithRun("lfed plugin list")
	var buf bytes.Buffer
	Print(&buf, "lfed", err, false)
	if got, want := buf.String(), "lfed: plugin \"x\" is not installed\nrun: lfed plugin list\n"; got != want {
		t.Errorf("plain = %q, want %q", got, want)
	}
	buf.Reset()
	Print(&buf, "lfed", err, true)
	if got, want := buf.String(), `{"error":{"code":"NOT_FOUND","exit_code":4,"message":"plugin \"x\" is not installed","run":"lfed plugin list","retryable":false}}`+"\n"; got != want {
		t.Errorf("json = %q, want %q", got, want)
	}
	buf.Reset()
	Print(&buf, "lfed", errors.New("boom"), true)
	if got, want := buf.String(), `{"error":{"code":"ERROR","exit_code":1,"message":"boom","retryable":false}}`+"\n"; got != want {
		t.Errorf("json without run = %q, want %q", got, want)
	}
	buf.Reset()
	Print(&buf, "lfed", New(General, "timeout").WithRetryable(true), true)
	if got, want := buf.String(), `{"error":{"code":"ERROR","exit_code":1,"message":"timeout","retryable":true}}`+"\n"; got != want {
		t.Errorf("json retryable = %q, want %q", got, want)
	}
}

func TestPrintJSONExitCodeAndRetryableByCode(t *testing.T) {
	cases := []struct {
		code Code
		exit int
	}{
		{General, 1},
		{Usage, 2},
		{AuthRequired, 3},
		{NotFound, 4},
		{Conflict, 5},
		{Untrusted, 6},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		Print(&buf, "lfed", New(tc.code, "fail"), true)
		want := fmt.Sprintf(`{"error":{"code":%q,"exit_code":%d,"message":"fail","retryable":false}}`+"\n", tc.code, tc.exit)
		if got := buf.String(); got != want {
			t.Errorf("%s: got %q, want %q", tc.code, got, want)
		}
	}
}

func TestRetryableOf(t *testing.T) {
	base := New(General, "transient")
	retryable := base.WithRetryable(true)
	if base.IsRetryable() {
		t.Error("WithRetryable MUST NOT mutate the receiver")
	}
	if !RetryableOf(retryable) {
		t.Error("WithRetryable(true) MUST be retryable")
	}
	if RetryableOf(retryable.WithRetryable(false)) {
		t.Error("WithRetryable(false) MUST NOT be retryable")
	}
	if !RetryableOf(fmt.Errorf("fetch: %w", retryable)) {
		t.Error("retryable MUST survive wrapping")
	}
	if RetryableOf(nil) || RetryableOf(errors.New("plain")) || RetryableOf(base) {
		t.Error("nil, plain, and default errors MUST NOT be retryable")
	}
	r2 := New(General, "also transient").WithRetryable(true)
	if !RetryableOf(errors.Join(retryable, r2)) {
		t.Error("joined retryable errors MUST be retryable")
	}
	if RetryableOf(errors.Join(retryable, base)) || RetryableOf(errors.Join(base, retryable)) {
		t.Error("mixed joined errors MUST NOT be retryable")
	}
}
