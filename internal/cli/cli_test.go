package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/h-t-a/jvm/internal/cli"
	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/store"
	"github.com/h-t-a/jvm/internal/vendor"
)

func buildSyntheticJDKTarGz(t *testing.T, ver string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	javaBin := platform.JavaBinaryName(runtime.GOOS)
	entries := []struct {
		name string
		body string
	}{
		{"jdk-" + ver + "/Contents/Home/bin/" + javaBin, "#!/bin/sh\necho " + ver + "\n"},
		{"jdk-" + ver + "/Contents/Home/release", "JAVA_VERSION=\"" + ver + "\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\n"},
	}
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

// Verifies [REQ-001-06], [REQ-001-07], [REQ-001-08], [REQ-001-09], [REQ-001-11]:
// End-to-end CLI flow (ls-remote -> install -> ls -> default -> __env use -> current -> doctor -> uninstall).
func TestReq001_11_CLIEndToEndFlow(t *testing.T) {
	// Isolate host JAVA_HOME so tests are deterministic on developer workstations.
	t.Setenv("JAVA_HOME", "")

	p, err := platform.Current()
	if err != nil {
		t.Fatalf("platform.Current: %v", err)
	}

	tarBytes, tarHash := buildSyntheticJDKTarGz(t, "21.0.10+7")

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jdk-21.tar.gz" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(tarBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	home := filepath.Join(t.TempDir(), ".jvm")
	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, ".jvmrc"), []byte("21\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		SchemaVersion:     1,
		DefaultVendor:     "temurin",
		OfflineMirrorOnly: true,
		CacheTTLSeconds:   3600,
		Aliases:           map[string]string{"lts": "temurin@21"},
		Mirrors:           map[string]string{},
		Releases: []config.ReleaseEntry{{
			Vendor:  "temurin",
			Version: "21.0.10+7",
			Major:   21,
			OS:      p.OS,
			Arch:    p.Arch,
			URL:     srv.URL + "/jdk-21.tar.gz",
			SHA256:  tarHash,
			Format:  "tar.gz",
		}},
	}

	dl, err := download.NewClient(download.Options{CACertPath: caPath})
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(home)
	reg := vendor.NewRegistry(cfg, dl, st.CacheDir())

	run := func(args ...string) (int, string, string) {
		var outBuf, errBuf bytes.Buffer
		app := &cli.App{
			Home:     home,
			Stdout:   &outBuf,
			Stderr:   &errBuf,
			Platform: p,
			Config:   cfg,
			Download: dl,
			Registry: reg,
			Store:    st,
			Version:  "0.1.0-test",
			CWD:      projectDir,
			ScanOS:   func() []store.InstalledJDK { return nil },
		}
		code := app.Run(context.Background(), args)
		return code, outBuf.String(), errBuf.String()
	}

	// 1. Fail-fast hint before JDK 21 is installed
	if code, _, errOut := run("use", "21"); code == 0 || !strings.Contains(errOut, "jvm install 21") {
		t.Fatalf("use uninstalled: code=%d stderr=%q", code, errOut)
	}

	// 2. ls-remote lists manifest JDK 21
	if code, out, errOut := run("ls-remote"); code != 0 || !strings.Contains(out, "21.0.10+7") {
		t.Fatalf("ls-remote: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. install 21 downloads, verifies SHA-256, unpacks & sets initial default
	if code, out, errOut := run("install", "21"); code != 0 || !strings.Contains(out, "21.0.10+7") {
		t.Fatalf("install 21: code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. ls and current resolve JAVA_HOME even when it points to ~/.jvm/current symlink / Windows NTFS junction ([REQ-002-05])
	t.Setenv("JAVA_HOME", st.CurrentLink())
	if code, out, errOut := run("ls"); code != 0 || !strings.Contains(out, "* temurin") || !strings.Contains(out, "(default)") {
		t.Fatalf("ls with symlink JAVA_HOME: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := run("current"); code != 0 || !strings.Contains(out, "temurin@21.0.10+7") {
		t.Fatalf("current with symlink JAVA_HOME: code=%d out=%q err=%q", code, out, errOut)
	}
	t.Setenv("JAVA_HOME", "")

	// 5. __env zsh use (reading .jvmrc automatically) emits JAVA_HOME & PATH exports
	if code, out, errOut := run("__env", "zsh", "use"); code != 0 || !strings.Contains(out, "export JAVA_HOME=") {
		t.Fatalf("__env zsh use: code=%d out=%q err=%q", code, out, errOut)
	}

	// 6. current reports active version
	if code, out, errOut := run("current"); code != 0 || !strings.Contains(out, "21.0.10+7") {
		t.Fatalf("current: code=%d out=%q err=%q", code, out, errOut)
	}

	// 7. doctor, config, version, and init zsh --apply succeed
	if code, out, errOut := run("doctor"); code != 0 || !strings.Contains(out, "OK") {
		t.Fatalf("doctor: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := run("config"); code != 0 || !strings.Contains(out, `"default_vendor": "temurin"`) {
		t.Fatalf("config: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := run("version"); code != 0 || !strings.Contains(out, "0.1.0-test") {
		t.Fatalf("version: code=%d out=%q err=%q", code, out, errOut)
	}
	profilePath := filepath.Join(t.TempDir(), ".zshrc")
	if code, _, errOut := run("init", "zsh", "--auto", "--apply", "--profile", profilePath); code != 0 {
		t.Fatalf("init zsh --apply: code=%d err=%q", code, errOut)
	}

	// 8. default updates ~/.jvm/current cleanly
	if code, out, errOut := run("default", "21"); code != 0 || !strings.Contains(out, "21.0.10+7") {
		t.Fatalf("default 21: code=%d out=%q err=%q", code, out, errOut)
	}

	// 9. uninstall removes managed JDK cleanly
	if code, _, errOut := run("uninstall", "21"); code != 0 {
		t.Fatalf("uninstall 21: code=%d err=%q", code, errOut)
	}

	// 10. use --install installs on demand
	if code, out, errOut := run("use", "21", "--install"); code != 0 || !strings.Contains(out, "21.0.10+7") {
		t.Fatalf("use 21 --install: code=%d out=%q err=%q", code, out, errOut)
	}

	// 11. import external JDK and verify uninstall refuses to delete it
	extDir := filepath.Join(t.TempDir(), "ext-jdk-17")
	javaBin := platform.JavaBinaryName(runtime.GOOS)
	if err := os.MkdirAll(filepath.Join(extDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "bin", javaBin), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "release"), []byte("JAVA_VERSION=\"17.0.13\"\nIMPLEMENTOR=\"Amazon.com Inc.\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run("import", extDir, "--alias", "corp-17"); code != 0 || !strings.Contains(out, "corp-17") {
		t.Fatalf("import: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, _, errOut := run("uninstall", "corretto@17"); code == 0 || !strings.Contains(errOut, "refusing to uninstall") {
		t.Fatalf("uninstall imported should fail: code=%d err=%q", code, errOut)
	}
}
