// Package selfupdate replaces the running lfed binary with a signed release
// and reports when a newer release exists.
package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/sigstore/sigstore-go/pkg/bundle"

	"go.ed.linuxfoundation.org/lfed/internal/sigverify"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

const (
	// repo is the GitHub repository that publishes lfed. SignerIdentity
	// pins the same name, so a release from another repository fails the
	// signature check.
	repo = "LF-Certification/lfed-cli"

	binaryName    = "lfed"
	checksumsName = "checksums.txt"
	bundleName    = "checksums.txt.sigstore.json"

	maxMetadataBytes = 1 << 20
	maxArchiveBytes  = 256 << 20

	apiTimeout = 15 * time.Second
)

// SignerIdentity returns the certificate identity that signs the release
// with the given tag. .github/workflows/release.yml produces it. You MUST
// NOT rename that workflow file: released binaries pin this identity.
func SignerIdentity(tag string) sigverify.Identity {
	return sigverify.Exact(sigverify.GitHubIssuer,
		"https://github.com/"+repo+"/.github/workflows/release.yml@refs/tags/"+tag)
}

type Client struct {
	HTTP *http.Client

	// APIBase and DownloadBase are the GitHub API and web origins.
	APIBase      string
	DownloadBase string

	// Token authenticates the API requests. Empty sends none. GitHub
	// limits requests without a token to 60 in one hour for each address.
	Token string

	// Verify checks the Sigstore bundle of checksums.txt for a release tag.
	Verify func(ctx context.Context, checksums, bundle []byte, tag string) error
}

func NewClient() *Client {
	return &Client{
		HTTP:         &http.Client{},
		APIBase:      "https://api.github.com",
		DownloadBase: "https://github.com",
		Token:        tokenFromEnv(),
		Verify:       verifyChecksums,
	}
}

func tokenFromEnv() string {
	for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

type Options struct {
	// Running is the version of the running binary.
	Running string

	// Executable is the path of the binary to replace.
	Executable string

	// Version is the release to install. Empty selects the newest release.
	Version string

	DryRun bool
}

type Result struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Updated bool   `json:"updated"`
	Note    string `json:"note,omitempty"`
}

// releaseVersion parses the version of a release build. A build from
// "make" between tags carries a prerelease suffix and is not a release.
func releaseVersion(v string) (*semver.Version, error) {
	parsed, err := semver.StrictNewVersion(v)
	if err != nil || parsed.Prerelease() != "" {
		return nil, clierr.Errorf(clierr.Conflict, "lfed %s is not a release build; \"lfed update\" replaces release builds only", v)
	}
	return parsed, nil
}

// NoSelfUpdateEnv disables "lfed update" and the notice for a newer
// release. A package manager that owns the binary sets it in a wrapper:
// the Nix store is read-only. LFED_NO_UPDATE_NOTIFIER silences the notice
// alone and leaves "lfed update" enabled.
const NoSelfUpdateEnv = "LFED_NO_SELF_UPDATE"

// Disabled reports whether NoSelfUpdateEnv is set.
func Disabled() bool {
	return os.Getenv(NoSelfUpdateEnv) != ""
}

// Update installs the release that opts selects over opts.Executable. With
// no opts.Version it installs the newest release when that is newer than
// the running version. With opts.Version it installs that release, older
// or newer.
func (c *Client) Update(ctx context.Context, opts Options) (Result, error) {
	r := Result{From: opts.Running}
	running, err := releaseVersion(opts.Running)
	if err != nil {
		return r, err
	}
	if Disabled() {
		return r, clierr.Errorf(clierr.Conflict, "%s disables \"lfed update\". Update lfed with the package manager that installed it.", NoSelfUpdateEnv)
	}
	var target *semver.Version
	if opts.Version == "" {
		if target, err = c.Latest(ctx); err != nil {
			return r, err
		}
	} else if target, err = semver.StrictNewVersion(strings.TrimPrefix(opts.Version, "v")); err != nil {
		return r, clierr.Errorf(clierr.Usage, "invalid version %q: %w", opts.Version, err)
	}
	r.To = target.String()
	if target.Equal(running) || (opts.Version == "" && target.LessThan(running)) {
		r.Note = "current"
		return r, nil
	}
	if opts.DryRun {
		r.Note = "dry run"
		return r, nil
	}
	archive, err := c.fetchArchive(ctx, r.To)
	if err != nil {
		return r, err
	}
	if err := replaceBinary(archive, opts.Executable); err != nil {
		return r, err
	}
	r.Updated = true
	return r, nil
}

// Latest returns the version of the newest release.
func (c *Client) Latest(ctx context.Context) (*semver.Version, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	url := c.APIBase + "/repos/" + repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	body, err := c.do(req, maxMetadataBytes)
	if err != nil {
		var status *statusError
		if errors.As(err, &status) && (status.Code == http.StatusForbidden || status.Code == http.StatusTooManyRequests) && c.Token == "" {
			return nil, fmt.Errorf("find the newest lfed release: %w; set GITHUB_TOKEN to raise the GitHub rate limit", err)
		}
		return nil, fmt.Errorf("find the newest lfed release: %w", err)
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("parse %s: %w", url, err)
	}
	v, err := semver.StrictNewVersion(strings.TrimPrefix(release.TagName, "v"))
	if err != nil {
		return nil, fmt.Errorf("newest release has tag %q: %w", release.TagName, err)
	}
	return v, nil
}

// fetchArchive returns the release archive for this platform. It verifies
// the signature of checksums.txt before it downloads the archive, and the
// archive against checksums.txt before it returns.
func (c *Client) fetchArchive(ctx context.Context, version string) ([]byte, error) {
	tag := "v" + version
	archiveName := fmt.Sprintf("lfed_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	checksums, err := c.download(ctx, tag, checksumsName, maxMetadataBytes)
	if err != nil {
		var status *statusError
		if errors.As(err, &status) && status.Code == http.StatusNotFound {
			return nil, clierr.Errorf(clierr.NotFound, "release %s does not exist, or it has no %s: %w", tag, checksumsName, err)
		}
		return nil, fmt.Errorf("release %s: %w", tag, err)
	}
	sigstoreBundle, err := c.download(ctx, tag, bundleName, maxMetadataBytes)
	if err != nil {
		return nil, fmt.Errorf("release %s: %w", tag, err)
	}
	if err := c.Verify(ctx, checksums, sigstoreBundle, tag); err != nil {
		return nil, fmt.Errorf("release %s: verify the signature of %s: %w", tag, checksumsName, err)
	}
	want, ok := checksumOf(checksums, archiveName)
	if !ok {
		return nil, fmt.Errorf("release %s has no build for %s/%s: %s does not list %s", tag, runtime.GOOS, runtime.GOARCH, checksumsName, archiveName)
	}
	archive, err := c.download(ctx, tag, archiveName, maxArchiveBytes)
	if err != nil {
		return nil, fmt.Errorf("release %s: %w", tag, err)
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, clierr.Errorf(clierr.Untrusted, "release %s: checksum mismatch for %s: expected %s, got %s", tag, archiveName, want, got)
	}
	return archive, nil
}

func (c *Client) download(ctx context.Context, tag, name string, limit int64) ([]byte, error) {
	url := c.DownloadBase + "/" + repo + "/releases/download/" + tag + "/" + name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return c.do(req, limit)
}

type statusError struct {
	URL    string
	Code   int
	Status string
}

func (e *statusError) Error() string { return fmt.Sprintf("GET %s: %s", e.URL, e.Status) }

func (c *Client) do(req *http.Request, limit int64) ([]byte, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{URL: req.URL.String(), Code: resp.StatusCode, Status: resp.Status}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", req.URL, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: response is larger than %d bytes", req.URL, limit)
	}
	return body, nil
}

func verifyChecksums(ctx context.Context, checksums, bundleJSON []byte, tag string) error {
	var b bundle.Bundle
	if err := b.UnmarshalJSON(bundleJSON); err != nil {
		return clierr.Errorf(clierr.Untrusted, "parse %s: %w", bundleName, err)
	}
	sum := sha256.Sum256(checksums)
	_, err := sigverify.Verify(ctx, []*bundle.Bundle{&b}, sum[:], SignerIdentity(tag))
	return err
}

// checksumOf returns the SHA-256 that checksums.txt lists for name.
func checksumOf(checksums []byte, name string) (string, bool) {
	for line := range strings.Lines(string(checksums)) {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == name {
			return fields[0], true
		}
	}
	return "", false
}

// replaceBinary extracts lfed from the archive into the directory of exe
// and renames it over exe. The rename is atomic, so exe is the old binary
// or the new binary at every instant. When exe is a symlink, the file that
// it points to is replaced and the symlink stays.
func replaceBinary(archive []byte, exe string) (err error) {
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	staged, err := os.CreateTemp(filepath.Dir(exe), ".lfed-*")
	if err != nil {
		return fmt.Errorf("stage the new binary: %w", err)
	}
	defer func() {
		if err != nil {
			_ = staged.Close()
			_ = os.Remove(staged.Name())
		}
	}()
	if err = extractBinary(archive, staged); err != nil {
		return err
	}
	// #nosec G302 -- staged replacement lfed binary must be executable
	if err = staged.Chmod(0o755); err != nil {
		return err
	}
	if err = staged.Close(); err != nil {
		return err
	}
	if err = os.Rename(staged.Name(), exe); err != nil {
		return fmt.Errorf("replace %s: %w", exe, err)
	}
	return nil
}

func extractBinary(archive []byte, dst io.Writer) error {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("release archive is not gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("release archive holds no file named %s", binaryName)
		}
		if err != nil {
			return fmt.Errorf("read release archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Name != binaryName {
			continue
		}
		if _, err := io.CopyN(dst, tr, hdr.Size); err != nil {
			return fmt.Errorf("extract %s: %w", binaryName, err)
		}
		return nil
	}
}
