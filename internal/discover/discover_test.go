package discover_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/h-t-a/jvm/internal/discover"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/store"
)

// Verifies [REQ-001-08]: Non-destructive OS JDK discovery reads release metadata and supports macOS Contents/Home & standard layouts.
func TestReq001_08_ScanPathsDiscoversJDKs(t *testing.T) {
	base := t.TempDir()
	javaBin := platform.JavaBinaryName(runtime.GOOS)

	// 1. macOS-style bundle
	macHome := filepath.Join(base, "temurin-21.jdk", "Contents", "Home")
	if err := os.MkdirAll(filepath.Join(macHome, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(macHome, "bin", javaBin), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(macHome, "release"), []byte("JAVA_VERSION=\"21.0.10\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Windows/Linux flat JDK directory (Zulu 8)
	zuluHome := filepath.Join(base, "zulu-8")
	if err := os.MkdirAll(filepath.Join(zuluHome, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zuluHome, "bin", javaBin), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zuluHome, "release"), []byte("JAVA_VERSION=\"1.8.0_482\"\nIMPLEMENTOR=\"Azul Systems, Inc.\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	found := discover.ScanPaths([]string{base})
	if len(found) != 2 {
		t.Fatalf("ScanPaths found %d JDKs, want 2: %+v", len(found), found)
	}

	var sawTemurin21, sawZulu8 bool
	for _, jdk := range found {
		if jdk.Kind != store.KindSystem {
			t.Fatalf("discovered JDK kind = %q, want system", jdk.Kind)
		}
		if jdk.Vendor == "temurin" && jdk.Major == 21 && jdk.JavaHome == macHome {
			sawTemurin21 = true
		}
		if jdk.Vendor == "zulu" && jdk.Major == 8 && jdk.JavaHome == zuluHome {
			sawZulu8 = true
		}
	}
	if !sawTemurin21 || !sawZulu8 {
		t.Fatalf("missing expected discovered JDKs: %+v", found)
	}
}
