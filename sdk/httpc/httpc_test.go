package httpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/config"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

func mustNew(t *testing.T, baseURL string, opts ...Option) *Client {
	t.Helper()
	c, err := New(baseURL, "tok", opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status   int
		body     string
		sentinel error
		want     string
	}{
		{401, `{"detail":"missing username claim"}`, ErrUnauthorized, "HTTP 401: missing username claim"},
		{403, `{"detail":"nope"}`, ErrForbidden, "HTTP 403: nope"},
		{404, `{"detail":"hosting target not found"}`, ErrNotFound, "HTTP 404: hosting target not found"},
		{409, `{"detail":"already decommissioned"}`, ErrConflict, "HTTP 409: already decommissioned"},
		{401, ``, ErrUnauthorized, "HTTP 401: Unauthorized"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("missing bearer: %q", r.Header.Get("Authorization"))
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		err := mustNew(t, srv.URL+"/").Do(context.Background(), http.MethodGet, "/x", nil, nil)
		srv.Close()
		if !errors.Is(err, tc.sentinel) {
			t.Errorf("%d: errors.Is failed: %v", tc.status, err)
		}
		if err.Error() != tc.want {
			t.Errorf("%d: got %q want %q", tc.status, err.Error(), tc.want)
		}
	}
}

func TestHTTPErrorIsAndAs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"detail":"busy"}`))
	}))
	defer srv.Close()
	err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/x", nil, nil)
	if !errors.Is(err, ErrConflict) {
		t.Errorf("errors.Is(ErrConflict) false: %v", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("errors.Is(ErrNotFound) true: %v", err)
	}
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 409 || httpErr.Message != "busy" {
		t.Fatalf("errors.As: got %#v", err)
	}
}

func TestHTTPErrorUnmappedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"detail":"boom"}`))
	}))
	defer srv.Close()
	err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/x", nil, nil)
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 500 || httpErr.Message != "boom" {
		t.Fatalf("got %#v", err)
	}
	if err.Error() != "HTTP 500: boom" {
		t.Errorf("message %q", err.Error())
	}
}

func TestHTTPErrorIsRetryable(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, 500, 502, 503, 504} {
		err := &HTTPError{StatusCode: status, Message: "busy"}
		if !err.IsRetryable() || !clierr.RetryableOf(err) {
			t.Errorf("status %d: want retryable", status)
		}
	}
	for _, status := range []int{400, 401, 403, 404, 409, 422} {
		err := &HTTPError{StatusCode: status, Message: "nope"}
		if err.IsRetryable() || clierr.RetryableOf(err) {
			t.Errorf("status %d: want non-retryable", status)
		}
	}
}

func TestHTTPErrorRawBodyAndValidationList(t *testing.T) {
	bodies := map[string]string{
		`plain text`: "plain text",
		`{"detail":[{"loc":["body"],"msg":"x"}]}`: `[{"loc":["body"],"msg":"x"}]`,
	}
	for body, want := range bodies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(422)
			_, _ = w.Write([]byte(body))
		}))
		err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/x", nil, nil)
		srv.Close()
		var httpErr *HTTPError
		if !errors.As(err, &httpErr) || httpErr.Message != want {
			t.Errorf("body %q: got %#v", body, err)
		}
	}
}

func TestDoRoundTripsJSON(t *testing.T) {
	type in struct {
		Status string `json:"status"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/v1/things/a" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("User-Agent") != "lfed-plugin/placement" {
			t.Errorf("headers %v", r.Header)
		}
		var got in
		if err := decode(r, &got); err != nil || got.Status != "Active" {
			t.Errorf("body %+v %v", got, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"Cordoned"}`))
	}))
	defer srv.Close()
	var out in
	c := mustNew(t, srv.URL, WithUserAgent("placement"), WithHTTPClient(srv.Client()))
	if err := c.Do(context.Background(), http.MethodPatch, "/v1/things/a", in{Status: "Active"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != "Cordoned" {
		t.Errorf("got %+v", out)
	}
}

func TestDoNoContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var out map[string]any
	if err := mustNew(t, srv.URL).Do(context.Background(), http.MethodDelete, "/x", nil, &out); err != nil {
		t.Fatal(err)
	}
}

func TestNewBaseURLValidation(t *testing.T) {
	for _, ok := range []string{"https://api.example.test", "http://localhost:8080/", "http://127.0.0.1", "http://[::1]:9"} {
		if _, err := New(ok, "tok"); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://example.com", "http://api.example.test/", "ftp://x", "", "not a url"} {
		if _, err := New(bad, "tok"); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEmptyTokenOmitsAuthorizationHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("unexpected Authorization header: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Do(context.Background(), http.MethodGet, "/public", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestResponseBodyCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"ok":true}`)) // 11 bytes
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 64)))
		}
	}))
	defer srv.Close()

	c := mustNew(t, srv.URL, WithMaxResponseBytes(11))
	var out map[string]bool
	if err := c.Do(context.Background(), http.MethodGet, "/ok", nil, &out); err != nil || !out["ok"] {
		t.Fatalf("at limit: out=%v err=%v", out, err)
	}
	err := c.Do(context.Background(), http.MethodGet, "/big", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds 11 bytes") {
		t.Fatalf("over limit: got %v, want size cap error", err)
	}
}

func TestHTTPErrorSanitizesControlCharsAndTruncates(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"ansi raw", "\x1b[31mboom\x1b[0m\r\nline2", "boom  line2"},
		{"osc raw", "\x1b]52;c;c2VjcmV0\x07denied", "denied"},
		{"ansi json detail", `{"detail":"\u001b[1mforbidden\u001b[0m"}`, "forbidden"},
		{"utf8 preserved", `{"detail":"café ✓"}`, "café ✓"},
		{"only controls falls back", "\x1b[31m\x00\x07", "Bad Gateway"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/x", nil, nil)
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || httpErr.Message != tc.want {
				t.Fatalf("got %q, want %q (err=%v)", httpErr.Message, tc.want, err)
			}
		})
	}

	t.Run("long raw body truncated", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(strings.Repeat("a", maxErrorMessageBytes+500)))
		}))
		defer srv.Close()
		err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/x", nil, nil)
		var httpErr *HTTPError
		if !errors.As(err, &httpErr) || !strings.HasSuffix(httpErr.Message, "...") || len(httpErr.Message) != maxErrorMessageBytes+3 {
			t.Fatalf("got len=%d msg=%q", len(httpErr.Message), httpErr.Message)
		}
	})
}

func TestDebugWriterAndContextRouting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	ctx := config.WithRuntime(context.Background(), config.Runtime{Verbose: true})
	c := mustNew(t, srv.URL, WithDebugWriter(&buf))
	if err := c.Do(ctx, http.MethodGet, "/x", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "lfed-plugin: debug: GET ") || !strings.Contains(buf.String(), "-> 204") {
		t.Fatalf("debug output = %q", buf.String())
	}

	ios, _, _, errOut := iostreams.Test()
	ctxWithIO := iostreams.WithContext(ctx, ios)
	if err := mustNew(t, srv.URL).Do(ctxWithIO, http.MethodGet, "/y", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "-> 204") {
		t.Fatalf("context IOStreams debug output = %q", errOut.String())
	}

	var quietBuf bytes.Buffer
	quietCtx := config.WithRuntime(context.Background(), config.Runtime{Verbose: false})
	if err := mustNew(t, srv.URL, WithDebugWriter(&quietBuf)).Do(quietCtx, http.MethodGet, "/z", nil, nil); err != nil {
		t.Fatal(err)
	}
	if quietBuf.Len() != 0 {
		t.Fatalf("unexpected debug output when verbose=false: %q", quietBuf.String())
	}
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}
