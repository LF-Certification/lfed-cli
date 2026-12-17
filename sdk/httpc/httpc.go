package httpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/config"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

// DefaultMaxResponseBytes is the default upper bound on HTTP response bodies
// read into memory by Client.Do. Override with WithMaxResponseBytes.
const DefaultMaxResponseBytes int64 = 10 << 20

const maxErrorMessageBytes = 1024

// TransportError reports a network or transport failure before an HTTP
// response was received. Error returns a concise lead sentence naming the
// target origin (scheme://host); Unwrap exposes the underlying error
// (typically *url.Error) for errors.As and errors.Is.
type TransportError struct {
	Target string
	Err    error
}

func (e *TransportError) Error() string {
	base := "could not reach API"
	if e.Target != "" {
		base = fmt.Sprintf("could not reach API at %s", e.Target)
	}
	if reason := transportReason(e.Err); reason != "" {
		return fmt.Sprintf("%s (%s)", base, reason)
	}
	return base
}

func (e *TransportError) Unwrap() error {
	return e.Err
}

func transportReason(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return "timed out"
	}
	return ""
}

type HTTPError struct {
	StatusCode int
	Message    string
	// Path is the request path (without query string) when returned by Client.Do.
	Path string
	// Gateway reports whether an API gateway rejected an unrouted 404 rather
	// than a backend service reporting a missing resource.
	Gateway bool
}

func (e *HTTPError) Error() string {
	if e.IsGatewayNotFound() {
		if e.Path != "" {
			return fmt.Sprintf("HTTP %d: API route %s not found", e.StatusCode, e.Path)
		}
		return fmt.Sprintf("HTTP %d: API route not found", e.StatusCode)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

func (e *HTTPError) Is(target error) bool {
	var t *HTTPError
	if !errors.As(target, &t) || t.StatusCode != e.StatusCode {
		return false
	}
	if e.StatusCode == http.StatusNotFound {
		return t.IsGatewayNotFound() == e.IsGatewayNotFound()
	}
	return true
}

// IsGatewayNotFound reports whether a 404 response came from an API gateway
// rejecting an unrouted path rather than from a backend service.
func (e *HTTPError) IsGatewayNotFound() bool {
	return e.StatusCode == http.StatusNotFound && e.Gateway
}

// ErrorCode maps the status to the shared exit codes: 401 and 403 exit 3,
// 404 exits 4 and 409 exits 5.
func (e *HTTPError) ErrorCode() clierr.Code {
	switch e.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return clierr.AuthRequired
	case http.StatusNotFound:
		return clierr.NotFound
	case http.StatusConflict:
		return clierr.Conflict
	}
	return clierr.General
}

// FixCommand names the login command for a rejected token.
func (e *HTTPError) FixCommand() string {
	if e.StatusCode == http.StatusUnauthorized {
		return "lfed auth login"
	}
	return ""
}

// IsRetryable reports whether a 5xx or 429 response may succeed on retry.
func (e *HTTPError) IsRetryable() bool {
	return e.StatusCode >= 500 || e.StatusCode == http.StatusTooManyRequests
}

var (
	ErrUnauthorized = &HTTPError{StatusCode: http.StatusUnauthorized}
	ErrForbidden    = &HTTPError{StatusCode: http.StatusForbidden}
	// ErrNotFound matches backend/service 404 responses. Use ErrGatewayNotFound
	// or (*HTTPError).IsGatewayNotFound to match unrouted API gateway 404s.
	ErrNotFound = &HTTPError{StatusCode: http.StatusNotFound}
	// ErrGatewayNotFound matches 404 responses returned by an API gateway for
	// an unrouted path rather than by a backend service.
	ErrGatewayNotFound = &HTTPError{StatusCode: http.StatusNotFound, Gateway: true}
	ErrConflict        = &HTTPError{StatusCode: http.StatusConflict}
)

type Client struct {
	baseURL          string
	token            string
	http             *http.Client
	userAgent        string
	debugWriter      io.Writer
	maxResponseBytes int64
}

func (c *Client) debugf(ctx context.Context, format string, args ...any) {
	debug := config.Debug()
	if rt, ok := config.RuntimeFromContext(ctx); ok {
		debug = rt.Debug()
	}
	if !debug {
		return
	}
	w := c.debugWriter
	if w == nil {
		if ios, ok := iostreams.FromContext(ctx); ok {
			w = ios.ErrOut
		}
	}
	if w == nil {
		return
	}
	_, _ = fmt.Fprintf(w, "lfed-plugin: debug: "+format+"\n", args...)
}

type Option func(*Client)

func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

func WithUserAgent(name string) Option {
	return func(c *Client) { c.userAgent = "lfed-plugin/" + name }
}

// WithDebugWriter directs HTTP debug logs to w instead of the context's
// IOStreams error stream. Passing nil discards debug output.
func WithDebugWriter(w io.Writer) Option {
	return func(c *Client) { c.debugWriter = w }
}

// WithIOStreams directs HTTP debug logs to ios.ErrOut.
func WithIOStreams(ios *iostreams.IOStreams) Option {
	return func(c *Client) {
		if ios != nil {
			c.debugWriter = ios.ErrOut
		}
	}
}

// WithMaxResponseBytes sets the maximum number of response body bytes Client.Do
// reads into memory. Non-positive values keep DefaultMaxResponseBytes.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) {
		if n > 0 {
			c.maxResponseBytes = n
		}
	}
}

func New(baseURL, token string, opts ...Option) (*Client, error) {
	base := strings.TrimRight(baseURL, "/")
	if err := checkBaseURL(base); err != nil {
		return nil, err
	}
	c := &Client{
		baseURL:          base,
		token:            token,
		http:             &http.Client{Timeout: 30 * time.Second},
		maxResponseBytes: DefaultMaxResponseBytes,
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(c.token) != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	started := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		c.debugf(ctx, "%s %s: %v", method, req.URL, err)
		return wrapTransportError(req.URL, err)
	}
	defer resp.Body.Close()
	limit := c.maxResponseBytes
	if limit <= 0 {
		limit = DefaultMaxResponseBytes
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	c.debugf(ctx, "%s %s -> %d (%d bytes, %s)", method, req.URL, resp.StatusCode, len(raw), time.Since(started).Round(time.Millisecond))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("read response: body exceeds %d bytes", limit)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, gateway := parseErrorResponse(resp.StatusCode, resp.Header, raw)
		reqPath := req.URL.Path
		if resp.Request != nil && resp.Request.URL != nil {
			reqPath = resp.Request.URL.Path
		}
		return &HTTPError{
			StatusCode: resp.StatusCode,
			Message:    msg,
			Path:       sanitizeMessage(reqPath),
			Gateway:    gateway,
		}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func wrapTransportError(reqURL *url.URL, err error) error {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err
	}
	return &TransportError{
		Target: targetOrigin(urlErr.URL, reqURL),
		Err:    err,
	}
}

func targetOrigin(rawURL string, fallback *url.URL) string {
	if rawURL != "" {
		if u, err := url.Parse(rawURL); err == nil && u.Scheme != "" && u.Host != "" {
			return sanitizeMessage(u.Scheme + "://" + u.Host)
		}
	}
	if fallback != nil && fallback.Scheme != "" && fallback.Host != "" {
		return sanitizeMessage(fallback.Scheme + "://" + fallback.Host)
	}
	return ""
}

func parseErrorResponse(status int, header http.Header, raw []byte) (string, bool) {
	var envelope struct {
		Detail  json.RawMessage `json:"detail"`
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		if len(envelope.Detail) > 0 {
			var s string
			if json.Unmarshal(envelope.Detail, &s) == nil {
				if msg := sanitizeMessage(s); msg != "" {
					return msg, false
				}
			} else if msg := sanitizeMessage(string(envelope.Detail)); msg != "" {
				return msg, false
			}
		}
		if len(envelope.Message) > 0 {
			var s string
			if json.Unmarshal(envelope.Message, &s) == nil {
				if msg := sanitizeMessage(s); msg != "" {
					return msg, status == http.StatusNotFound && isGatewayNotFoundMessage(msg)
				}
			}
		}
	}
	gateway := status == http.StatusNotFound && isGatewayNotFoundHeader(header)
	if msg := sanitizeMessage(string(raw)); msg != "" {
		return msg, gateway
	}
	return http.StatusText(status), gateway
}

func isGatewayNotFoundMessage(msg string) bool {
	switch strings.ToLower(strings.TrimSpace(msg)) {
	case "not found", "route not found", "no route matched with those values":
		return true
	default:
		return false
	}
}

func isGatewayNotFoundHeader(h http.Header) bool {
	if h == nil {
		return false
	}
	errType := strings.TrimSpace(h.Get("X-Amzn-Errortype"))
	if errType == "" {
		return false
	}
	prefix, _, _ := strings.Cut(errType, ":")
	return strings.EqualFold(strings.TrimSpace(prefix), "NotFoundException")
}

// sanitizeMessage strips ANSI escape sequences and control characters from a
// server error body, collapses line breaks and tabs to spaces, and caps length
// so untrusted responses cannot inject terminal controls or flood stderr.
func sanitizeMessage(s string) string {
	s = stripANSI(strings.ToValidUTF8(s, ""))
	var b strings.Builder
	b.Grow(min(len(s), maxErrorMessageBytes))
	for _, r := range s {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			continue
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimSpace(b.String())
	if len(clean) <= maxErrorMessageBytes {
		return clean
	}
	cut := maxErrorMessageBytes
	for cut > 0 && !utf8.RuneStart(clean[cut]) {
		cut--
	}
	return strings.TrimSpace(clean[:cut]) + "..."
}

func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			b.WriteByte(s[i])
			i++
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch s[i] {
		case '[': // CSI: ESC [ params intermediates final
			i++
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			if i < len(s) {
				i++
			}
		case ']': // OSC: ESC ] payload (BEL | ESC \)
			i++
			for i < len(s) {
				if s[i] == '\x07' {
					i++
					break
				}
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		default:
			if s[i] >= 0x40 && s[i] <= 0x5f {
				i++
			}
		}
	}
	return b.String()
}

func checkBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" {
		switch u.Scheme {
		case "https":
			return nil
		case "http":
			if isLoopback(u.Hostname()) {
				return nil
			}
		}
	}
	return fmt.Errorf("API base URL %q must use https (plain http is allowed for loopback only)", raw)
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
