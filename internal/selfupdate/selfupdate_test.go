package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

type entry struct{ name, body string }

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// release is a fake GitHub that serves one release. A test passes
// functions to newRelease to break one part of it; the fields MUST NOT
// change after the server starts.
type release struct {
	latest    string
	archive   []byte
	checksums string
	verifyErr error
	apiStatus int

	mu       sync.Mutex
	requests []request

	verified []string
}

type request struct{ path, auth string }

func archiveName(version string) string {
	return fmt.Sprintf("lfed_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
}

func newRelease(t *testing.T, version, binary string, change ...func(*release)) (*release, *Client) {
	t.Helper()
	r := &release{latest: version, apiStatus: http.StatusOK}
	r.archive = tarGz(t, entry{"LICENSE", "license"}, entry{"lfed", binary})
	sum := sha256.Sum256(r.archive)
	r.checksums = "0000  lfed_" + version + "_plan9_mips.tar.gz\n" + hex.EncodeToString(sum[:]) + "  " + archiveName(version) + "\n"
	for _, fn := range change {
		fn(r)
	}
	download := "/" + repo + "/releases/download/v" + version + "/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.requests = append(r.requests, request{req.URL.Path, req.Header.Get("Authorization")})
		r.mu.Unlock()
		switch req.URL.Path {
		case "/repos/" + repo + "/releases/latest":
			w.WriteHeader(r.apiStatus)
			fmt.Fprintf(w, `{"tag_name": "v%s"}`, r.latest)
		case download + checksumsName:
			fmt.Fprint(w, r.checksums)
		case download + bundleName:
			fmt.Fprint(w, "bundle")
		case download + archiveName(version):
			_, _ = w.Write(r.archive)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	return r, &Client{
		HTTP:         srv.Client(),
		APIBase:      srv.URL,
		DownloadBase: srv.URL,
		Verify: func(_ context.Context, checksums, bundle []byte, tag string) error {
			if string(checksums) != r.checksums || string(bundle) != "bundle" {
				t.Errorf("verify got checksums %q and bundle %q", checksums, bundle)
			}
			r.verified = append(r.verified, tag)
			return r.verifyErr
		},
	}
}

// seen returns the requests whose path ends in suffix. An empty suffix
// returns every request.
func (r *release) seen(suffix string) []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []request
	for _, req := range r.requests {
		if strings.HasSuffix(req.path, suffix) {
			out = append(out, req)
		}
	}
	return out
}

// installed writes a fake lfed binary and returns its path.
func installed(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "lfed")
	if err := os.WriteFile(exe, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe
}

// assertBinary checks the content of exe and that its directory holds no
// staging file.
func assertBinary(t *testing.T, exe, want string) {
	t.Helper()
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("binary = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(exe))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".lfed-") {
			t.Errorf("staging file %s left behind", e.Name())
		}
	}
}

func TestUpdateReplacesBinary(t *testing.T) {
	r, c := newRelease(t, "0.2.0", "new")
	c.Token = "secret"
	exe := installed(t)

	got, err := c.Update(context.Background(), Options{Running: "0.1.0", Executable: exe})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Result{From: "0.1.0", To: "0.2.0", Updated: true}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	assertBinary(t, exe, "new")
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
	if len(r.verified) != 1 || r.verified[0] != "v0.2.0" {
		t.Errorf("verified tags = %v, want [v0.2.0]", r.verified)
	}
	if api := r.seen("/releases/latest"); len(api) != 1 || api[0].auth != "Bearer secret" {
		t.Errorf("API requests = %v, want one with the token", api)
	}
	for _, req := range r.seen("") {
		if !strings.HasSuffix(req.path, "/releases/latest") && req.auth != "" {
			t.Errorf("download %s sent Authorization; the token MUST go to the API only", req.path)
		}
	}
}

func TestUpdateThroughSymlink(t *testing.T) {
	_, c := newRelease(t, "0.2.0", "new")
	exe := installed(t)
	link := filepath.Join(t.TempDir(), "lfed")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}

	if _, err := c.Update(context.Background(), Options{Running: "0.1.0", Executable: link}); err != nil {
		t.Fatal(err)
	}
	assertBinary(t, exe, "new")
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced: %v %v", info, err)
	}
}

// LFED_NO_SELF_UPDATE disables Update. It refuses before it contacts
// GitHub and leaves the binary alone.
func TestUpdateDisabled(t *testing.T) {
	r, c := newRelease(t, "0.2.0", "new")
	exe := installed(t)
	t.Setenv(NoSelfUpdateEnv, "1")
	_, err := c.Update(context.Background(), Options{Running: "0.1.0", Executable: exe})
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.Conflict || !strings.Contains(err.Error(), NoSelfUpdateEnv) {
		t.Errorf("Update = %v, want a CONFLICT error that names %s", err, NoSelfUpdateEnv)
	}
	if got := r.seen(""); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	assertBinary(t, exe, "old")
}

func TestUpdateRejectsBadRelease(t *testing.T) {
	cases := []struct {
		name        string
		break_      func(r *release)
		wantErr     string
		wantArchive bool
	}{
		{
			name:    "signature",
			break_:  func(r *release) { r.verifyErr = errors.New("wrong signer") },
			wantErr: "wrong signer",
		},
		{
			name:        "checksum",
			break_:      func(r *release) { r.archive = tarGz(t, entry{"lfed", "tampered"}) },
			wantErr:     "checksum mismatch",
			wantArchive: true,
		},
		{
			name:    "platform",
			break_:  func(r *release) { r.checksums = "0000  lfed_0.2.0_plan9_mips.tar.gz\n" },
			wantErr: runtime.GOOS + "/" + runtime.GOARCH,
		},
		{
			name: "no binary",
			break_: func(r *release) {
				r.archive = tarGz(t, entry{"LICENSE", "license"}, entry{"bin/lfed", "nested"})
				sum := sha256.Sum256(r.archive)
				r.checksums = hex.EncodeToString(sum[:]) + "  " + archiveName("0.2.0") + "\n"
			},
			wantErr:     "no file named lfed",
			wantArchive: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := newRelease(t, "0.2.0", "new", tc.break_)
			exe := installed(t)

			got, err := c.Update(context.Background(), Options{Running: "0.1.0", Executable: exe})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if got.Updated {
				t.Error("result reports an update")
			}
			assertBinary(t, exe, "old")
			if got := len(r.seen(archiveName("0.2.0"))) == 1; got != tc.wantArchive {
				t.Errorf("archive downloaded = %v, want %v", !tc.wantArchive, tc.wantArchive)
			}
		})
	}
}

func TestUpdatePlan(t *testing.T) {
	cases := []struct {
		name    string
		latest  string
		opts    Options
		want    Result
		wantErr string
		binary  string
	}{
		{"current", "0.2.0", Options{Running: "0.2.0"}, Result{From: "0.2.0", To: "0.2.0", Note: "current"}, "", "old"},
		{"newest is older", "0.2.0", Options{Running: "0.3.0"}, Result{From: "0.3.0", To: "0.2.0", Note: "current"}, "", "old"},
		{"dry run", "0.2.0", Options{Running: "0.1.0", DryRun: true}, Result{From: "0.1.0", To: "0.2.0", Note: "dry run"}, "", "old"},
		{"pinned downgrade", "0.9.0", Options{Running: "0.3.0", Version: "v0.2.0"}, Result{From: "0.3.0", To: "0.2.0", Updated: true}, "", "new"},
		{"pinned current", "0.9.0", Options{Running: "0.2.0", Version: "0.2.0"}, Result{From: "0.2.0", To: "0.2.0", Note: "current"}, "", "old"},
		{"dev build", "0.2.0", Options{Running: "dev"}, Result{From: "dev"}, "not a release build", "old"},
		{"build between tags", "0.2.0", Options{Running: "0.1.1-3-g1129bdd"}, Result{From: "0.1.1-3-g1129bdd"}, "not a release build", "old"},
		{"bad version", "0.2.0", Options{Running: "0.1.0", Version: "latest"}, Result{From: "0.1.0"}, `invalid version "latest"`, "old"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, c := newRelease(t, "0.2.0", "new", func(r *release) { r.latest = tc.latest })
			tc.opts.Executable = installed(t)

			got, err := c.Update(context.Background(), tc.opts)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("result = %+v, want %+v", got, tc.want)
			}
			assertBinary(t, tc.opts.Executable, tc.binary)
			if tc.binary == "old" && len(r.seen(checksumsName)) != 0 {
				t.Error("downloaded a release that it did not install")
			}
		})
	}
}

func TestSignerIdentity(t *testing.T) {
	id := SignerIdentity("v0.2.0")
	if id.Issuer != "https://token.actions.githubusercontent.com" {
		t.Errorf("issuer = %s", id.Issuer)
	}
	re := regexp.MustCompile(id.SANRegex)
	for san, ok := range map[string]bool{
		"https://github.com/LF-Certification/lfed-cli/.github/workflows/release.yml@refs/tags/v0.2.0":         true,
		"https://github.com/LF-Certification/lfed-cli/.github/workflows/release.yml@refs/tags/v0.2.01":        false,
		"https://github.com/LF-Certification/lfed-cli/.github/workflows/release.yml@refs/tags/v0x2x0":         false,
		"https://github.com/LF-Certification/lfed-cli/.github/workflows/release.yml@refs/heads/main":          false,
		"https://github.com/LF-Certification/lfed-cli/.github/workflows/catalog-publish.yml@refs/tags/v0.2.0": false,
		"https://github.com/evil/lfed-cli/.github/workflows/release.yml@refs/tags/v0.2.0":                     false,
	} {
		if re.MatchString(san) != ok {
			t.Errorf("SAN %s: match = %v, want %v", san, !ok, ok)
		}
	}
}

// cacheDir points os.UserCacheDir at a temporary directory and returns
// the path of the stamp file.
func cacheDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(cache, "lfed", "update-check")
}

func TestNewerRelease(t *testing.T) {
	ctx := context.Background()
	stamp := cacheDir(t)
	r, c := newRelease(t, "0.2.0", "new")

	got, err := c.NewerRelease(ctx, "0.1.0")
	if err != nil || got != "0.2.0" {
		t.Fatalf("first check = %q, %v; want 0.2.0", got, err)
	}
	got, err = c.NewerRelease(ctx, "0.1.0")
	if n := len(r.seen("")); err != nil || got != "" || n != 1 {
		t.Fatalf("second check = %q, %v after %d requests; want no notice and 1 request", got, err, n)
	}

	old := time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339)
	if err := os.WriteFile(stamp, []byte(old+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = c.NewerRelease(ctx, "0.1.0")
	if n := len(r.seen("")); err != nil || got != "0.2.0" || n != 2 {
		t.Fatalf("check after 25 hours = %q, %v after %d requests; want 0.2.0 and 2 requests", got, err, n)
	}
}

func TestNewerReleaseQuiet(t *testing.T) {
	ctx := context.Background()

	t.Run("running the newest release", func(t *testing.T) {
		cacheDir(t)
		_, c := newRelease(t, "0.2.0", "new")
		if got, err := c.NewerRelease(ctx, "0.2.0"); err != nil || got != "" {
			t.Errorf("check = %q, %v; want no notice", got, err)
		}
	})

	t.Run("not a release build", func(t *testing.T) {
		cacheDir(t)
		r, c := newRelease(t, "0.2.0", "new")
		got, err := c.NewerRelease(ctx, "dev")
		if n := len(r.seen("")); err != nil || got != "" || n != 0 {
			t.Errorf("check = %q, %v after %d requests; want no notice and no request", got, err, n)
		}
	})

	t.Run("a failed check waits for the next interval", func(t *testing.T) {
		cacheDir(t)
		r, c := newRelease(t, "0.2.0", "new", func(r *release) { r.apiStatus = http.StatusInternalServerError })
		if got, err := c.NewerRelease(ctx, "0.1.0"); err == nil || got != "" {
			t.Errorf("failed check = %q, %v; want an error", got, err)
		}
		got, err := c.NewerRelease(ctx, "0.1.0")
		if n := len(r.seen("")); err != nil || got != "" || n != 1 {
			t.Errorf("check after a failure = %q, %v after %d requests; want no notice and 1 request", got, err, n)
		}
	})
}
