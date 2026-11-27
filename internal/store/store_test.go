package store_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/store"
)

func makeFakeJDK(t *testing.T, root string, macBundle bool) string {
	t.Helper()
	javaHome := root
	if macBundle {
		javaHome = filepath.Join(root, "Contents", "Home")
	}
	binDir := filepath.Join(javaHome, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	javaBin := platform.JavaBinaryName(runtime.GOOS)
	if err := os.WriteFile(filepath.Join(binDir, javaBin), []byte("stub"), 0o755); err != nil {
		t.Fatalf("write java stub: %v", err)
	}
	releaseContent := "JAVA_VERSION=\"21.0.10\"\nIMPLEMENTOR=\"Eclipse Adoptium\"\n"
	if err := os.WriteFile(filepath.Join(javaHome, "release"), []byte(releaseContent), 0o644); err != nil {
		t.Fatalf("write release: %v", err)
	}
	return javaHome
}

// Verifies [REQ-001-06], [REQ-001-07], [REQ-001-08], [REQ-SEC-07]:
// Atomic install, user-scope current symlink/NTFS junction (zero Admin), import without copy, and safe managed-only uninstall.
func TestReq001_07_StoreInstallDefaultImportUninstall(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".jvm")
	st := store.New(home)
	if err := st.EnsureLayout(); err != nil {
		t.Fatalf("EnsureLayout: %v", err)
	}

	// Lock & unlock
	unlock, err := st.Lock("temurin-21.0.10+7")
	if err != nil {
		t.Fatalf("Lock error: %v", err)
	}
	unlock()

	// Stage a macOS-bundle-style JDK and install atomically.
	staging := filepath.Join(st.TmpDir(), "stage-21")
	makeFakeJDK(t, filepath.Join(staging, "jdk-21.0.10+7"), true)
	jdk, err := st.InstallFromDir("temurin-21.0.10+7", "temurin", "21.0.10+7", 21, staging)
	if err != nil {
		t.Fatalf("InstallFromDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(jdk.JavaHome, "bin", platform.JavaBinaryName(runtime.GOOS))); err != nil {
		t.Fatalf("installed JavaHome missing java binary: %v", err)
	}

	// SetDefault creates symlink (Unix) or NTFS junction (Windows, non-Admin).
	if err := st.SetDefault(jdk.JavaHome); err != nil {
		t.Fatalf("SetDefault: %v", err)
	}
	gotDefault, err := st.ReadDefault()
	if err != nil {
		t.Fatalf("ReadDefault: %v", err)
	}
	if filepath.Clean(gotDefault) != filepath.Clean(jdk.JavaHome) {
		t.Fatalf("ReadDefault = %q, want %q", gotDefault, jdk.JavaHome)
	}

	// Import external JDK without copying files.
	extDir := filepath.Join(t.TempDir(), "external-jdk-17")
	extHome := makeFakeJDK(t, extDir, false)
	imported, err := st.Import("corp-17", extDir)
	if err != nil {
		t.Fatalf("Import error: %v", err)
	}
	if imported.Kind != store.KindImported || imported.JavaHome != extHome {
		t.Fatalf("unexpected imported JDK: %+v", imported)
	}

	// Uninstall refuses external/imported or traversal IDs.
	if err := st.Uninstall("../outside"); err == nil {
		t.Fatalf("expected traversal uninstall to fail")
	}
	if err := st.Uninstall(imported.ID); err == nil {
		t.Fatalf("expected uninstall of imported JDK to be refused")
	}
	if _, err := os.Stat(extHome); err != nil {
		t.Fatalf("external JDK directory must remain untouched: %v", err)
	}

	// Uninstall removes managed JDK and cleans dangling current link.
	if err := st.Uninstall(jdk.ID); err != nil {
		t.Fatalf("Uninstall managed JDK: %v", err)
	}
	managed, err := st.ListManaged()
	if err != nil || len(managed) != 0 {
		t.Fatalf("expected 0 managed JDKs after uninstall, got %+v (err=%v)", managed, err)
	}
}
