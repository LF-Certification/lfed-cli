// Fuzzes HTTP error response parsing and HTTPError status mapping across
// arbitrary status codes and malformed or non-JSON response bodies.

package httpc

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func FuzzMessage(f *testing.F) {
	seeds := []struct {
		status int
		raw    []byte
	}{
		{http.StatusUnauthorized, []byte(`{"detail":"missing username claim"}`)},
		{http.StatusForbidden, []byte(`{"detail":"denied"}`)},
		{http.StatusNotFound, []byte(`{"detail":"not found"}`)},
		{http.StatusConflict, []byte(`{"detail":"already exists"}`)},
		{http.StatusUnprocessableEntity, []byte(`{"detail":[{"loc":["body"],"msg":"bad"}]}`)},
		{http.StatusInternalServerError, []byte(`{"detail":null}`)},
		{http.StatusInternalServerError, []byte(`{"detail":""}`)},
		{http.StatusInternalServerError, []byte(`{"detail":123}`)},
		{http.StatusInternalServerError, []byte(`{"detail":{"nested":true}}`)},
		{http.StatusBadRequest, []byte(`{"other":"field"}`)},
		{http.StatusUnauthorized, []byte(``)},
		{http.StatusUnauthorized, []byte("   \r\n\t  ")},
		{http.StatusBadGateway, []byte("Bad Gateway\n")},
		{http.StatusForbidden, []byte(`{truncated`)},
		{0, []byte{0xff, 0xfe, 0x00}},
		{-1, []byte(`{"DETAIL":"uppercase"}`)},
		{999, []byte(`[]`)},
	}
	for _, s := range seeds {
		f.Add(s.status, s.raw)
	}

	f.Fuzz(func(t *testing.T, status int, raw []byte) {
		got := message(status, raw)

		// Deterministic output.
		if again := message(status, raw); again != got {
			t.Fatalf("non-deterministic message(%d, %q): %q vs %q", status, raw, got, again)
		}

		// Whitespace-only or empty bodies fall back to http.StatusText(status).
		if len(bytes.TrimSpace(raw)) == 0 {
			if want := http.StatusText(status); got != want {
				t.Fatalf("whitespace body: got %q, want %q", got, want)
			}
		}

		// Non-JSON non-empty bodies return trimmed text verbatim.
		if !json.Valid(raw) {
			if trimmed := strings.TrimSpace(string(raw)); trimmed != "" && got != trimmed {
				t.Fatalf("non-JSON body %q: got %q, want %q", raw, got, trimmed)
			}
		}

		// HTTPError methods must respect the status mapping contract for every status.
		he := &HTTPError{StatusCode: status, Message: got}
		if errStr := he.Error(); !strings.Contains(errStr, got) {
			t.Fatalf("HTTPError.Error() %q missing message %q", errStr, got)
		}
		var wantCode clierr.Code
		switch status {
		case http.StatusUnauthorized, http.StatusForbidden:
			wantCode = clierr.AuthRequired
		case http.StatusNotFound:
			wantCode = clierr.NotFound
		case http.StatusConflict:
			wantCode = clierr.Conflict
		default:
			wantCode = clierr.General
		}
		if he.ErrorCode() != wantCode {
			t.Fatalf("status %d: ErrorCode() = %q, want %q", status, he.ErrorCode(), wantCode)
		}
		wantFix := ""
		if status == http.StatusUnauthorized {
			wantFix = "lfed auth login"
		}
		if he.FixCommand() != wantFix {
			t.Fatalf("status %d: FixCommand() = %q, want %q", status, he.FixCommand(), wantFix)
		}
	})
}
