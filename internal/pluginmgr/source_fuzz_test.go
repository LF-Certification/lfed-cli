// Fuzzes ParseSource so malformed plugin install arguments (local paths,
// catalog names, or OCI refs) never panic or break source-type invariants.

package pluginmgr

import (
	"path/filepath"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func FuzzParseSource(f *testing.F) {
	digest := "sha256:" + strings.Repeat("a", 64)
	seeds := []string{
		"",
		".",
		"..",
		"./lfed-hello",
		"../lfed-hello",
		"/usr/local/bin/lfed-hello",
		"~/bin/lfed-hello",
		"~",
		"~/",
		"cluster",
		"cluster@1.2.0",
		"cluster@" + digest,
		"acme/cluster",
		"acme/cluster@1.2.0",
		"acme/cluster@" + digest,
		"default/cluster",
		"localhost/foo",
		"localhost:5000/org/foo:1.0.0",
		"ghcr.io/acme/tools/foo",
		"ghcr.io/acme/tools/foo:2.0.0",
		"ghcr.io/acme/tools/foo@" + digest,
		"ghcr.io/acme/foo@sha512:" + strings.Repeat("0", 128),
		"ghcr.io/acme/Foo",
		"ghcr.io/acme/foo:bad:tag",
		"a/b/c",
		"Acme/cluster",
		"Cluster",
		"cluster@1@2",
		"cluster@sha256:abc",
		"cluster@",
		"@1.0.0",
		"/",
		"///",
		"\x00",
		"./\x00",
		"ghcr.io/acme/foo\n",
		"[::1]:5000/org/foo",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, arg string) {
		src, err := ParseSource(arg)
		if err != nil {
			if src != (Source{}) {
				t.Fatalf("ParseSource(%q) returned non-zero Source %+v alongside err %v", arg, src, err)
			}
			if err.Error() == "" {
				t.Fatalf("ParseSource(%q) returned empty error message", arg)
			}
			if code := clierr.ExitCode(err); code != clierr.ExitUsage && code != clierr.ExitError {
				t.Fatalf("ParseSource(%q) unexpected exit code %d for %v", arg, code, err)
			}
			return
		}

		// String() and Name() must never panic and String() must never be "unknown".
		str := src.String()
		if str == "" || str == "unknown" {
			t.Fatalf("ParseSource(%q) = %+v; invalid String() %q", arg, src, str)
		}
		_ = src.Name()

		switch src.Type {
		case SourcePath:
			if src.Path == "" || !filepath.IsAbs(src.Path) {
				t.Fatalf("ParseSource(%q): non-absolute path %q", arg, src.Path)
			}
			if src.Ref != "" || src.Catalog != "" || src.Version != "" || src.Digest != "" || src.Pinned {
				t.Fatalf("ParseSource(%q): unexpected fields on path source %+v", arg, src)
			}
		case SourceCatalog:
			if !nameRe.MatchString(src.Ref) {
				t.Fatalf("ParseSource(%q): catalog ref %q fails nameRe", arg, src.Ref)
			}
			if src.Catalog == DefaultCatalogAlias || src.Catalog == "localhost" {
				t.Fatalf("ParseSource(%q): forbidden catalog alias %q", arg, src.Catalog)
			}
			if src.Path != "" {
				t.Fatalf("ParseSource(%q): unexpected path %q on catalog source", arg, src.Path)
			}
			checkPinInvariants(t, arg, src)
		case SourceOCI:
			if !strings.Contains(src.Ref, "/") {
				t.Fatalf("ParseSource(%q): OCI ref %q missing registry/repository separator", arg, src.Ref)
			}
			if !nameRe.MatchString(src.Name()) {
				t.Fatalf("ParseSource(%q): OCI plugin name %q fails nameRe", arg, src.Name())
			}
			if src.Path != "" || src.Catalog != "" {
				t.Fatalf("ParseSource(%q): unexpected path/catalog on OCI source %+v", arg, src)
			}
			checkPinInvariants(t, arg, src)
		default:
			t.Fatalf("ParseSource(%q): unknown Source.Type %q", arg, src.Type)
		}
	})
}

func checkPinInvariants(t *testing.T, arg string, src Source) {
	t.Helper()
	if src.Version != "" && src.Digest != "" {
		t.Fatalf("ParseSource(%q): both Version %q and Digest %q set", arg, src.Version, src.Digest)
	}
	wantPinned := src.Version != "" || src.Digest != ""
	if src.Pinned != wantPinned {
		t.Fatalf("ParseSource(%q): Pinned=%v, want %v (src=%+v)", arg, src.Pinned, wantPinned, src)
	}
	if src.Digest != "" && !digestRe.MatchString(src.Digest) {
		t.Fatalf("ParseSource(%q): invalid digest %q", arg, src.Digest)
	}
}
