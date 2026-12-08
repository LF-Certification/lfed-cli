// Package sigverify checks Sigstore bundles against a certificate identity.
package sigverify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

const GitHubIssuer = "https://token.actions.githubusercontent.com"

// Identity is the certificate identity that MUST have signed an artifact.
type Identity struct {
	Issuer   string
	SANRegex string
}

// Exact returns the identity whose certificate SAN equals san.
func Exact(issuer, san string) Identity {
	return Identity{Issuer: issuer, SANRegex: "^" + regexp.QuoteMeta(san) + "$"}
}

// Verify returns the result of the first bundle whose signature over the
// SHA-256 digest is valid for id. When no signature is valid the error has
// the code UNTRUSTED. A failure to fetch the trusted root has no code: the
// caller can retry it.
func Verify(ctx context.Context, bundles []*bundle.Bundle, sha256 []byte, id Identity) (*verify.VerificationResult, error) {
	trusted, err := trustedRoot(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch Sigstore trusted root: %w", err)
	}
	v, err := verify.NewVerifier(trusted,
		verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1),
		verify.WithObserverTimestamps(1))
	if err != nil {
		return nil, err
	}
	cert, err := verify.NewShortCertificateIdentity(id.Issuer, "", "", id.SANRegex)
	if err != nil {
		return nil, err
	}
	policy := verify.NewPolicy(verify.WithArtifactDigest("sha256", sha256), verify.WithCertificateIdentity(cert))
	var errs []error
	for _, b := range bundles {
		res, err := v.Verify(b, policy)
		if err == nil {
			return res, nil
		}
		errs = append(errs, err)
	}
	return nil, clierr.Errorf(clierr.Untrusted, "no signature from %s (issuer %s) is valid: %w", id.SANRegex, id.Issuer, errors.Join(errs...))
}

func trustedRoot(ctx context.Context) (*root.TrustedRoot, error) {
	opts := tuf.DefaultOptions().WithContext(ctx)
	if dir, err := os.UserCacheDir(); err == nil {
		opts = opts.WithCachePath(filepath.Join(dir, "lfed", "sigstore"))
	}
	return root.FetchTrustedRootWithOptions(opts)
}
