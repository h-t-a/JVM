package extract_test

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/h-t-a/jvm/internal/extract"
)

func buildTarGz(t *testing.T, entries []struct {
	name     string
	body     string
	typeflag byte
	linkname string
}) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create tar.gz: %v", err)
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o755,
			Size:     int64(len(e.body)),
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header: %v", err)
		}
		if tf == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatalf("write tar body: %v", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return p
}

func buildZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create zip: %v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return p
}

// Verifies [REQ-001-06]: Clean extraction of valid .tar.gz and .zip archives.
func TestReq001_06_TarZipExtractValid(t *testing.T) {
	tarPath := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "jdk-21.0.10+7/Contents/Home/bin/java", body: "#!/bin/sh\necho 21\n"},
	})
	destTar := t.TempDir()
	if err := extract.Extract(tarPath, "tar.gz", destTar); err != nil {
		t.Fatalf("Extract tar.gz error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destTar, "jdk-21.0.10+7", "Contents", "Home", "bin", "java")); err != nil {
		t.Fatalf("expected extracted java binary: %v", err)
	}

	zipPath := buildZip(t, map[string]string{
		"jdk-21.0.10+7/bin/java.exe": "stub-exe",
	})
	destZip := t.TempDir()
	if err := extract.Extract(zipPath, "zip", destZip); err != nil {
		t.Fatalf("Extract zip error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destZip, "jdk-21.0.10+7", "bin", "java.exe")); err != nil {
		t.Fatalf("expected extracted java.exe: %v", err)
	}
}

// Verifies [REQ-SEC-03]: Reject Tar-Slip, Zip-Slip, absolute paths, and escaping symlinks.
func TestReqSec03_RejectZipAndTarSlip(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "target")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("mkdir dest: %v", err)
	}

	// 1. Tar-Slip ../escape
	evilTar := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "../escape.txt", body: "evil"},
	})
	if err := extract.Extract(evilTar, "tar.gz", dest); err == nil {
		t.Fatalf("expected Tar-Slip ../escape.txt to be rejected")
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("Tar-Slip wrote outside dest directory!")
	}

	// 2. Tar escaping symlink
	evilLinkTar := buildTarGz(t, []struct {
		name     string
		body     string
		typeflag byte
		linkname string
	}{
		{name: "jdk/evil-link", typeflag: tar.TypeSymlink, linkname: "../../../../etc/passwd"},
	})
	if err := extract.Extract(evilLinkTar, "tar.gz", dest); err == nil {
		t.Fatalf("expected escaping symlink in tar to be rejected")
	}

	// 3. Zip-Slip ../escape
	evilZip := buildZip(t, map[string]string{
		"../../escape-zip.txt": "evil",
	})
	if err := extract.Extract(evilZip, "zip", dest); err == nil {
		t.Fatalf("expected Zip-Slip to be rejected")
	}
}
