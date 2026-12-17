package httpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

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

func TestTransportErrorFormatting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	var debugBuf bytes.Buffer
	ctx := config.WithRuntime(context.Background(), config.Runtime{Verbose: true})
	err := mustNew(t, closedURL, WithDebugWriter(&debugBuf)).Do(ctx, http.MethodGet, "/v1/items?secret=tok", nil, nil)
	if err == nil {
		t.Fatal("expected transport error against closed server, got nil")
	}

	wantMsg := "could not reach API at " + closedURL
	if err.Error() != wantMsg {
		t.Errorf("Error() = %q, want %q", err.Error(), wantMsg)
	}
	if strings.Contains(err.Error(), "dial tcp") || strings.Contains(err.Error(), "/v1/items") || strings.Contains(err.Error(), "secret=tok") {
		t.Errorf("Error() leaked raw transport or URL path/query details: %q", err.Error())
	}

	var transportErr *TransportError
	if !errors.As(err, &transportErr) || transportErr.Target != closedURL {
		t.Errorf("errors.As(*TransportError) = %#v, want Target=%q", transportErr, closedURL)
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Errorf("errors.As(*url.Error) = false for %T (%v)", err, err)
	}
	if got := clierr.CodeOf(err); got != clierr.General {
		t.Errorf("clierr.CodeOf = %q, want %q", got, clierr.General)
	}
	if got := clierr.ExitCode(err); got != clierr.ExitError {
		t.Errorf("clierr.ExitCode = %d, want %d", got, clierr.ExitError)
	}
	if clierr.RetryableOf(err) {
		t.Errorf("clierr.RetryableOf = true, want false")
	}
	if !strings.Contains(debugBuf.String(), "lfed-plugin: debug: GET ") || !strings.Contains(debugBuf.String(), "connection refused") {
		t.Errorf("verbose debug log missing raw transport error: %q", debugBuf.String())
	}

	var jsonBuf bytes.Buffer
	clierr.Print(&jsonBuf, "lfed demo", err, true)
	var env struct {
		Error struct {
			Code      clierr.Code `json:"code"`
			ExitCode  int         `json:"exit_code"`
			Message   string      `json:"message"`
			Retryable bool        `json:"retryable"`
		} `json:"error"`
	}
	if jerr := json.Unmarshal(jsonBuf.Bytes(), &env); jerr != nil {
		t.Fatalf("invalid JSON error envelope %q: %v", jsonBuf.String(), jerr)
	}
	if env.Error.Code != clierr.General || env.Error.ExitCode != clierr.ExitError || env.Error.Message != wantMsg || env.Error.Retryable {
		t.Errorf("JSON error envelope = %+v, want code=%s exit=%d msg=%q retryable=false", env.Error, clierr.General, clierr.ExitError, wantMsg)
	}
}

func TestTransportErrorUnwrapsContextErrorsAndRedactsUserinfo(t *testing.T) {
	t.Run("canceled context remains matchable and names reason", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := mustNew(t, srv.URL).Do(ctx, http.MethodGet, "/items", nil, nil)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("errors.Is(context.Canceled) = false: %v", err)
		}
		var urlErr *url.Error
		if !errors.As(err, &urlErr) {
			t.Errorf("errors.As(*url.Error) = false: %v", err)
		}
		want := "could not reach API at " + srv.URL + " (canceled)"
		if err.Error() != want {
			t.Errorf("Error() = %q, want %q", err.Error(), want)
		}
	})

	t.Run("timeout remains matchable and names reason", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer func() {
			close(release)
			srv.Close()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err := mustNew(t, srv.URL).Do(ctx, http.MethodGet, "/slow", nil, nil)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(context.DeadlineExceeded) = false: %v", err)
		}
		var urlErr *url.Error
		if !errors.As(err, &urlErr) || !urlErr.Timeout() {
			t.Errorf("errors.As(*url.Error) timeout = false: %v", err)
		}
		want := "could not reach API at " + srv.URL + " (timed out)"
		if err.Error() != want {
			t.Errorf("Error() = %q, want %q", err.Error(), want)
		}
	})

	t.Run("redirect failure names redirect target without userinfo or query", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		closedURL := closed.URL
		closed.Close()

		u, err := url.Parse(closedURL)
		if err != nil {
			t.Fatal(err)
		}
		redirectTarget := u.Scheme + "://alice:secret@" + u.Host + "/private?token=xyz"

		redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, redirectTarget, http.StatusFound)
		}))
		defer redir.Close()

		doErr := mustNew(t, redir.URL).Do(context.Background(), http.MethodGet, "/start", nil, nil)
		want := "could not reach API at " + closedURL
		if doErr == nil || doErr.Error() != want {
			t.Fatalf("Error() = %v, want %q", doErr, want)
		}
		if strings.Contains(doErr.Error(), "alice") || strings.Contains(doErr.Error(), "secret") || strings.Contains(doErr.Error(), "xyz") {
			t.Errorf("Error() leaked credentials or query: %q", doErr.Error())
		}
	})

	t.Run("empty target fallback", func(t *testing.T) {
		err := &TransportError{Err: errors.New("boom")}
		if err.Error() != "could not reach API" {
			t.Errorf("Error() = %q, want %q", err.Error(), "could not reach API")
		}
	})
}

func TestGateway404DistinguishedFromService404(t *testing.T) {
	gatewayCases := []struct {
		name    string
		body    string
		headers map[string]string
		wantMsg string
	}{
		{
			name:    "AWS API Gateway HTTP API v2",
			body:    `{"message":"Not Found"}`,
			wantMsg: "Not Found",
		},
		{
			name:    "AWS API Gateway REST API v1 capitalized key",
			body:    `{"Message":"Not Found"}`,
			headers: map[string]string{"X-Amzn-Errortype": "NotFoundException"},
			wantMsg: "Not Found",
		},
		{
			name:    "AWS API Gateway header with empty body",
			body:    ``,
			headers: map[string]string{"X-Amzn-Errortype": "NotFoundException:http://internal"},
			wantMsg: "Not Found",
		},
		{
			name:    "Kong unrouted path",
			body:    `{"message":"no Route matched with those values"}`,
			wantMsg: "no Route matched with those values",
		},
		{
			name:    "generic route not found",
			body:    `{"message":"Route not found"}`,
			wantMsg: "Route not found",
		},
		{
			name:    "ANSI wrapped gateway message",
			body:    `{"message":"\u001b[31mNot Found\u001b[0m"}`,
			wantMsg: "Not Found",
		},
	}

	for _, tc := range gatewayCases {
		t.Run("gateway/"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/v1/targets/abc?debug=1", nil, nil)
			if errors.Is(err, ErrNotFound) {
				t.Errorf("gateway 404 matched ErrNotFound; plugins would mask missing route as missing resource: %v", err)
			}
			if !errors.Is(err, ErrGatewayNotFound) {
				t.Errorf("gateway 404 did not match ErrGatewayNotFound: %v", err)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("errors.As(*HTTPError) = false: %v", err)
			}
			if !httpErr.IsGatewayNotFound() {
				t.Errorf("IsGatewayNotFound() = false, want true")
			}
			if httpErr.Message != tc.wantMsg {
				t.Errorf("Message = %q, want %q", httpErr.Message, tc.wantMsg)
			}
			if httpErr.Path != "/v1/targets/abc" {
				t.Errorf("Path = %q, want %q", httpErr.Path, "/v1/targets/abc")
			}
			if err.Error() != "HTTP 404: API route /v1/targets/abc not found" {
				t.Errorf("Error() = %q, want %q", err.Error(), "HTTP 404: API route /v1/targets/abc not found")
			}
			if got := clierr.CodeOf(err); got != clierr.NotFound {
				t.Errorf("clierr.CodeOf = %q, want %q", got, clierr.NotFound)
			}
			if got := clierr.ExitCode(err); got != clierr.ExitNotFound {
				t.Errorf("clierr.ExitCode = %d, want %d", got, clierr.ExitNotFound)
			}
		})
	}

	serviceCases := []struct {
		name    string
		body    string
		headers map[string]string
		wantErr string
	}{
		{
			name:    "FastAPI detail message",
			body:    `{"detail":"hosting target not found"}`,
			wantErr: "HTTP 404: hosting target not found",
		},
		{
			name:    "detail takes precedence over gateway message",
			body:    `{"detail":"target abc not found","message":"Not Found"}`,
			wantErr: "HTTP 404: target abc not found",
		},
		{
			name:    "specific resource message field",
			body:    `{"message":"target abc not found"}`,
			wantErr: "HTTP 404: target abc not found",
		},
		{
			name:    "specific resource message preserved despite gateway header",
			body:    `{"message":"target abc not found"}`,
			headers: map[string]string{"X-Amzn-Errortype": "NotFoundException"},
			wantErr: "HTTP 404: target abc not found",
		},
		{
			name:    "empty 404 without gateway headers",
			body:    ``,
			wantErr: "HTTP 404: Not Found",
		},
	}

	for _, tc := range serviceCases {
		t.Run("service/"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				for k, v := range tc.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/v1/targets/abc", nil, nil)
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("service 404 did not match ErrNotFound: %v", err)
			}
			if errors.Is(err, ErrGatewayNotFound) {
				t.Errorf("service 404 matched ErrGatewayNotFound: %v", err)
			}
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || httpErr.IsGatewayNotFound() {
				t.Fatalf("unexpected HTTPError: %#v", httpErr)
			}
			if err.Error() != tc.wantErr {
				t.Errorf("Error() = %q, want %q", err.Error(), tc.wantErr)
			}
		})
	}

	t.Run("non-404 JSON message extracted cleanly with existing clierr mapping", func(t *testing.T) {
		for _, tc := range []struct {
			status   int
			body     string
			sentinel error
			wantCode clierr.Code
			wantRun  string
			wantErr  string
		}{
			{http.StatusUnauthorized, `{"message":"Unauthorized"}`, ErrUnauthorized, clierr.AuthRequired, "lfed auth login", "HTTP 401: Unauthorized"},
			{http.StatusForbidden, `{"message":"Missing Authentication Token"}`, ErrForbidden, clierr.AuthRequired, "", "HTTP 403: Missing Authentication Token"},
			{http.StatusConflict, `{"message":"already exists"}`, ErrConflict, clierr.Conflict, "", "HTTP 409: already exists"},
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			err := mustNew(t, srv.URL).Do(context.Background(), http.MethodGet, "/v1/targets/abc", nil, nil)
			srv.Close()

			if !errors.Is(err, tc.sentinel) {
				t.Errorf("%d: did not match sentinel: %v", tc.status, err)
			}
			if errors.Is(err, ErrGatewayNotFound) {
				t.Errorf("%d: matched ErrGatewayNotFound: %v", tc.status, err)
			}
			if err.Error() != tc.wantErr {
				t.Errorf("%d: Error() = %q, want %q", tc.status, err.Error(), tc.wantErr)
			}
			if got := clierr.CodeOf(err); got != tc.wantCode {
				t.Errorf("%d: CodeOf = %q, want %q", tc.status, got, tc.wantCode)
			}
			if got := clierr.RunOf(err); got != tc.wantRun {
				t.Errorf("%d: RunOf = %q, want %q", tc.status, got, tc.wantRun)
			}
		}
	})

	t.Run("ErrGatewayNotFound sentinel formats cleanly without Path", func(t *testing.T) {
		if got, want := ErrGatewayNotFound.Error(), "HTTP 404: API route not found"; got != want {
			t.Errorf("ErrGatewayNotFound.Error() = %q, want %q", got, want)
		}
	})
}
