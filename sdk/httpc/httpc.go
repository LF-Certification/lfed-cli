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

type HTTPError struct {
	StatusCode int
	Message    string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

func (e *HTTPError) Is(target error) bool {
	var t *HTTPError
	return errors.As(target, &t) && t.StatusCode == e.StatusCode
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
	ErrNotFound     = &HTTPError{StatusCode: http.StatusNotFound}
	ErrConflict     = &HTTPError{StatusCode: http.StatusConflict}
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
		return err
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
		return &HTTPError{StatusCode: resp.StatusCode, Message: message(resp.StatusCode, raw)}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func message(status int, raw []byte) string {
	var envelope struct {
		Detail json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Detail) > 0 {
		var s string
		if json.Unmarshal(envelope.Detail, &s) == nil {
			if msg := sanitizeMessage(s); msg != "" {
				return msg
			}
		} else if msg := sanitizeMessage(string(envelope.Detail)); msg != "" {
			return msg
		}
	}
	if msg := sanitizeMessage(string(raw)); msg != "" {
		return msg
	}
	return http.StatusText(status)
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
