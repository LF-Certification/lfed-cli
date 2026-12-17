// Fuzzes HTTP error response parsing and HTTPError status mapping across
// arbitrary status codes and malformed or non-JSON response bodies.

package httpc

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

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
		{http.StatusNotFound, []byte(`{"message":"Not Found"}`)},
		{http.StatusNotFound, []byte(`{"Message":"Not Found"}`)},
		{http.StatusNotFound, []byte(`{"message":"no Route matched with those values"}`)},
		{http.StatusNotFound, []byte(`{"message":"Route not found"}`)},
		{http.StatusNotFound, []byte(`{"message":"target abc not found"}`)},
		{http.StatusNotFound, []byte(`{"detail":"target abc not found","message":"Not Found"}`)},
		{http.StatusNotFound, []byte(`{"detail":null,"message":"Not Found"}`)},
		{http.StatusNotFound, []byte(`{"message":"\u001b[31mNot Found\u001b[0m"}`)},
		{http.StatusForbidden, []byte(`{"message":"Missing Authentication Token"}`)},
		{http.StatusConflict, []byte(`{"detail":"already exists"}`)},
		{http.StatusUnprocessableEntity, []byte(`{"detail":[{"loc":["body"],"msg":"bad"}]}`)},
		{http.StatusInternalServerError, []byte(`{"detail":null}`)},
		{http.StatusInternalServerError, []byte(`{"detail":""}`)},
		{http.StatusInternalServerError, []byte(`{"detail":123}`)},
		{http.StatusInternalServerError, []byte(`{"detail":{"nested":true}}`)},
		{http.StatusInternalServerError, []byte(`{"message":null}`)},
		{http.StatusInternalServerError, []byte(`{"message":""}`)},
		{http.StatusInternalServerError, []byte(`{"message":123}`)},
		{http.StatusBadRequest, []byte(`{"other":"field"}`)},
		{http.StatusUnauthorized, []byte(``)},
		{http.StatusUnauthorized, []byte("   \r\n\t  ")},
		{http.StatusBadGateway, []byte("Bad Gateway\n")},
		{http.StatusBadGateway, []byte("\x1b[31mred\x1b[0m \x1b]52;c;ZGF0YQ==\x07ok")},
		{http.StatusForbidden, []byte(`{truncated`)},
		{0, []byte{0xff, 0xfe, 0x00}},
		{-1, []byte(`{"DETAIL":"uppercase"}`)},
		{999, []byte(`[]`)},
	}
	for _, s := range seeds {
		f.Add(s.status, s.raw)
	}

	f.Fuzz(func(t *testing.T, status int, raw []byte) {
		got, gateway := parseErrorResponse(status, nil, raw)

		// Deterministic output.
		if again, againGW := parseErrorResponse(status, nil, raw); again != got || againGW != gateway {
			t.Fatalf("non-deterministic parseErrorResponse(%d, %q): (%q,%t) vs (%q,%t)", status, raw, got, gateway, again, againGW)
		}

		if status != http.StatusNotFound && gateway {
			t.Fatalf("status %d classified as gateway 404 for body %q", status, raw)
		}

		// Whitespace-only or empty bodies fall back to http.StatusText(status).
		if len(bytes.TrimSpace(raw)) == 0 {
			if want := http.StatusText(status); got != want {
				t.Fatalf("whitespace body: got %q, want %q", got, want)
			}
		}

		// Output must be terminal-safe valid UTF-8 with bounded length.
		if !utf8.ValidString(got) {
			t.Fatalf("message(%d, %q) returned invalid UTF-8: %q", status, raw, got)
		}
		if strings.ContainsFunc(got, unicode.IsControl) {
			t.Fatalf("message(%d, %q) leaked control characters: %q", status, raw, got)
		}
		if maxLen := maxErrorMessageBytes + len("..."); len(got) > maxLen && got != http.StatusText(status) {
			t.Fatalf("message(%d, %q) exceeded max length: %d > %d", status, raw, len(got), maxLen)
		}

		// HTTPError methods must respect the status mapping contract for every status.
		he := &HTTPError{StatusCode: status, Message: got, Path: "/x", Gateway: gateway}
		errStr := he.Error()
		if !utf8.ValidString(errStr) || strings.ContainsFunc(errStr, unicode.IsControl) {
			t.Fatalf("HTTPError.Error() not terminal-safe: %q", errStr)
		}
		if he.IsGatewayNotFound() {
			if !errors.Is(he, ErrGatewayNotFound) || errors.Is(he, ErrNotFound) {
				t.Fatalf("gateway 404 sentinel mismatch for %#v", he)
			}
		} else {
			if !strings.Contains(errStr, got) {
				t.Fatalf("HTTPError.Error() %q missing message %q", errStr, got)
			}
			if status == http.StatusNotFound && (!errors.Is(he, ErrNotFound) || errors.Is(he, ErrGatewayNotFound)) {
				t.Fatalf("service 404 sentinel mismatch for %#v", he)
			}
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
