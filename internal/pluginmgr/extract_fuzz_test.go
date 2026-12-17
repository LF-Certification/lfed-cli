// Fuzzes extractBinary so hostile or corrupt OCI tar.gz archives cannot panic,
// write outside the target file, or exceed the size limit.

package pluginmgr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func buildFuzzTarGz(entries []tarEntry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typeflag, Mode: 0o755, Size: int64(len(e.body))}
		if e.typeflag != tar.TypeReg {
			hdr.Size = 0
			hdr.Linkname = "/etc/passwd"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			panic(err)
		}
		if hdr.Size > 0 {
			if _, err := tw.Write(e.body); err != nil {
				panic(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		panic(err)
	}
	if err := gz.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func FuzzExtractBinary(f *testing.F) {
	const fuzzLimit int64 = 64 << 10
	oldLimit := maxLayerBytes
	maxLayerBytes = fuzzLimit
	f.Cleanup(func() { maxLayerBytes = oldLimit })

	bin := []byte("#!/bin/sh\necho hi\n")
	many := make([]tarEntry, maxTarEntries+1)
	for i := range many {
		many[i] = tarEntry{name: fmt.Sprintf("f%d", i), typeflag: tar.TypeReg}
	}

	var emptyGz bytes.Buffer
	gz := gzip.NewWriter(&emptyGz)
	_ = gz.Close()

	valid := buildFuzzTarGz([]tarEntry{
		{name: "LICENSE", typeflag: tar.TypeReg, body: []byte("MIT")},
		{name: "dist/lfed-x", typeflag: tar.TypeReg, body: bin},
	})
	f.Add(valid, "lfed-x")
	f.Add(buildFuzzTarGz([]tarEntry{
		{name: "../../lfed-x", typeflag: tar.TypeReg, body: bin},
	}), "lfed-x")
	f.Add(buildFuzzTarGz([]tarEntry{
		{name: "lfed-x", typeflag: tar.TypeSymlink},
		{name: "lfed-x", typeflag: tar.TypeReg, body: bin},
	}), "lfed-x")
	f.Add(buildFuzzTarGz([]tarEntry{
		{name: "lfed-x", typeflag: tar.TypeSymlink},
	}), "lfed-x")
	f.Add(buildFuzzTarGz([]tarEntry{
		{name: "lfed-x", typeflag: tar.TypeLink},
		{name: "lfed-x/", typeflag: tar.TypeDir},
	}), "lfed-x")
	f.Add(buildFuzzTarGz(append(many, tarEntry{name: "lfed-x", typeflag: tar.TypeReg, body: bin})), "lfed-x")
	f.Add(buildFuzzTarGz([]tarEntry{
		{name: "lfed-x", typeflag: tar.TypeReg, body: make([]byte, fuzzLimit+4096)},
	}), "lfed-x")
	f.Add(emptyGz.Bytes(), "lfed-x")
	f.Add(valid[:len(valid)/2], "lfed-x")
	f.Add([]byte("not gzip at all"), "lfed-x")
	f.Add([]byte{}, "lfed-x")
	f.Add(valid, "")
	f.Add(valid, ".")

	dir := f.TempDir()
	dst := filepath.Join(dir, "out")

	f.Fuzz(func(t *testing.T, data []byte, want string) {
		_ = os.Remove(dst)

		err := extractBinary(bytes.NewReader(data), want, dst)

		// No files other than dst may ever be created in dir (no path traversal).
		entries, rerr := os.ReadDir(dir)
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, e := range entries {
			if e.Name() != "out" {
				t.Fatalf("unexpected file %q created in temp dir", e.Name())
			}
		}

		if err != nil {
			if fi, serr := os.Stat(dst); serr == nil {
				// Partial write on overflow is bounded by maxLayerBytes+1.
				if fi.Size() > fuzzLimit+1 {
					t.Fatalf("partial extracted size %d exceeds bound %d", fi.Size(), fuzzLimit+1)
				}
			}
			return
		}

		fi, serr := os.Lstat(dst)
		if serr != nil {
			t.Fatalf("extractBinary succeeded but dst missing: %v", serr)
		}
		if !fi.Mode().IsRegular() {
			t.Fatalf("extracted dst is not a regular file: mode %v", fi.Mode())
		}
		if fi.Size() > fuzzLimit {
			t.Fatalf("extracted size %d exceeds maxLayerBytes %d", fi.Size(), fuzzLimit)
		}
		if fi.Mode().Perm()&0o100 == 0 {
			t.Fatalf("extracted file is not owner-executable: mode %o", fi.Mode().Perm())
		}
	})
}
