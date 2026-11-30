package platform_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/h-t-a/jvm/internal/platform"
)

// Verifies [REQ-001-03]: OS/arch normalization and macOS Contents/Home resolution.
func TestReq001_03_DetectOSArchAndMacOSHome(t *testing.T) {
	info, err := platform.Current()
	if err != nil {
		t.Fatalf("Current() error: %v", err)
	}
	if info.OS == "" || info.Arch == "" {
		t.Fatalf("Current() returned empty OS/Arch: %+v", info)
	}

	if got, err := platform.Normalize("darwin", "arm64"); err != nil || got.OS != "darwin" || got.Arch != "arm64" {
		t.Fatalf("Normalize(darwin, arm64) = %+v, %v", got, err)
	}
	if got, err := platform.Normalize("windows", "amd64"); err != nil || got.OS != "windows" || got.Arch != "amd64" {
		t.Fatalf("Normalize(windows, amd64) = %+v, %v", got, err)
	}
	if _, err := platform.Normalize("plan9", "386"); err == nil {
		t.Fatalf("expected error for unsupported platform")
	}

	// Verify macOS bundle Contents/Home resolution.
	root := t.TempDir()
	javaBin := platform.JavaBinaryName(runtime.GOOS)
	macHome := filepath.Join(root, "Contents", "Home")
	if err := os.MkdirAll(filepath.Join(macHome, "bin"), 0o755); err != nil {
		t.Fatalf("mkdir macHome: %v", err)
	}
	if err := os.WriteFile(filepath.Join(macHome, "bin", javaBin), []byte("stub"), 0o755); err != nil {
		t.Fatalf("write stub java: %v", err)
	}
	resolved, err := platform.ResolveJavaHome(root)
	if err != nil {
		t.Fatalf("ResolveJavaHome error: %v", err)
	}
	if resolved != macHome {
		t.Fatalf("ResolveJavaHome = %q, want %q", resolved, macHome)
	}
}
