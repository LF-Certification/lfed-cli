package pluginmgr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry/remote"

	"go.ed.linuxfoundation.org/lfed/internal/sigverify"
	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

const (
	bundleArtifactType = "application/vnd.dev.sigstore.bundle.v0.3+json"

	maxBundleBytes = 1 << 20

	maxReferrerPages = 4

	maxReferrers = 16
)

// signerFor picks the identity that MUST have signed a plugin. Flags win.
// A catalog entry supplies an exact identity for its version. A full OCI
// reference with no flags has no trust anchor and is an error.
func signerFor(src Source, version string, opts Options, entry *CatalogEntry) (sigverify.Identity, error) {
	id, issuer := opts.CertificateIdentityRegexp, opts.CertificateOIDCIssuer
	switch {
	case id != "" && issuer != "":
		if _, err := regexp.Compile(id); err != nil {
			return sigverify.Identity{}, clierr.Errorf(clierr.Usage, "--certificate-identity-regexp: %w", err)
		}
		return sigverify.Identity{Issuer: issuer, SANRegex: id}, nil
	case id != "" || issuer != "":
		return sigverify.Identity{}, clierr.New(clierr.Usage, "--certificate-identity-regexp and --certificate-oidc-issuer must be set together")
	case entry != nil:
		if version == "" {
			return sigverify.Identity{}, fmt.Errorf("%s has no %s annotation; the signer identity needs the version", src, ocispec.AnnotationVersion)
		}
		return sigverify.Exact(entry.Signer.Issuer, entry.Signer.expand(entry.Name, version)), nil
	}
	return sigverify.Identity{}, clierr.Errorf(clierr.Usage, "%s is not in a plugin catalog; pass --certificate-identity-regexp and --certificate-oidc-issuer to verify its signature, or --allow-unsigned for a registry you control",
		src.Ref)
}

// verifySignature returns the facts of the certificate whose signature passed.
func verifySignature(ctx context.Context, repo *remote.Repository, ref string, desc ocispec.Descriptor, s sigverify.Identity) (*attestation, error) {
	if desc.Digest.Algorithm() != digest.SHA256 {
		return nil, fmt.Errorf("%s: index digest %s is not sha256", ref, desc.Digest)
	}
	want, err := hex.DecodeString(desc.Digest.Encoded())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	bundles, err := referrerBundles(ctx, repo, desc)
	if err != nil {
		return nil, fmt.Errorf("%s: read signatures: %w", ref, err)
	}
	if len(bundles) == 0 {
		return nil, clierr.Errorf(clierr.Untrusted, "%s has no Sigstore signature; pass --allow-unsigned only for a registry you control", ref)
	}
	res, err := sigverify.Verify(ctx, bundles, want, s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	return certificateFacts(res), nil
}

func certificateFacts(res *verify.VerificationResult) *attestation {
	if res == nil || res.Signature == nil || res.Signature.Certificate == nil {
		return &attestation{}
	}
	c := res.Signature.Certificate
	return &attestation{
		Signature:  Signature{Issuer: c.Issuer, Identity: c.SubjectAlternativeName, BuildRun: c.RunInvocationURI},
		Repository: c.SourceRepositoryURI,
		Revision:   c.SourceRepositoryDigest,
	}
}

func referrerBundles(ctx context.Context, repo *remote.Repository, desc ocispec.Descriptor) ([]*bundle.Bundle, error) {
	var referrers []ocispec.Descriptor
	err := repo.Referrers(ctx, desc, bundleArtifactType, func(page []ocispec.Descriptor) error {
		if len(referrers)+len(page) > maxReferrers {
			return fmt.Errorf("more than %d signature referrers", maxReferrers)
		}
		referrers = append(referrers, page...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []*bundle.Bundle
	for _, r := range referrers {
		data, err := content.FetchAll(ctx, repo.Manifests(), r)
		if err != nil {
			return nil, fmt.Errorf("fetch referrer %s: %w", r.Digest, err)
		}
		layer, err := parseBundleReferrer(data)
		if err != nil {
			return nil, fmt.Errorf("referrer %s: %w", r.Digest, err)
		}
		raw, err := content.FetchAll(ctx, repo.Blobs(), layer)
		if err != nil {
			return nil, fmt.Errorf("fetch bundle %s: %w", layer.Digest, err)
		}
		var b bundle.Bundle
		if err := b.UnmarshalJSON(raw); err != nil {
			return nil, fmt.Errorf("parse bundle %s: %w", layer.Digest, err)
		}
		out = append(out, &b)
	}
	return out, nil
}

func parseBundleReferrer(data []byte) (ocispec.Descriptor, error) {
	var m ocispec.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("parse manifest: %w", err)
	}
	var layers []ocispec.Descriptor
	for _, l := range m.Layers {
		if l.MediaType == bundleArtifactType {
			layers = append(layers, l)
		}
	}
	if len(layers) != 1 {
		return ocispec.Descriptor{}, fmt.Errorf("manifest has %d Sigstore bundle layers; expected 1", len(layers))
	}
	if layers[0].Size > maxBundleBytes {
		return ocispec.Descriptor{}, fmt.Errorf("bundle is %d bytes; the limit is %d", layers[0].Size, maxBundleBytes)
	}
	return layers[0], nil
}
