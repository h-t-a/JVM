package spec_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/spec"
)

// Verifies [REQ-001-02]: Upward directory walk for .jvmrc with .java-version fallback and comment ignoring.
func TestReq001_02_WalkParentDirsAndFallback(t *testing.T) {
	cfg := &config.Config{SchemaVersion: 1, DefaultVendor: "temurin", Aliases: map[string]string{"lts": "temurin@21"}}

	root := t.TempDir()
	nested := filepath.Join(root, "service", "module", "src")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	// Only .java-version exists in root -> fallback should pick it up.
	if err := os.WriteFile(filepath.Join(root, ".java-version"), []byte("# fallback\n17\n"), 0o644); err != nil {
		t.Fatalf("write .java-version: %v", err)
	}
	res, err := spec.ResolveFromDir(nested, cfg)
	if err != nil {
		t.Fatalf("ResolveFromDir fallback unexpected error: %v", err)
	}
	if res == nil || res.SourceKind != ".java-version" || res.Spec.Version != "17" {
		t.Fatalf("fallback res = %+v, want .java-version 17", res)
	}

	// Add .jvmrc closer in root/service -> .jvmrc takes precedence.
	serviceDir := filepath.Join(root, "service")
	if err := os.WriteFile(filepath.Join(serviceDir, ".jvmrc"), []byte("\n# team pinned\nzulu@8\n"), 0o644); err != nil {
		t.Fatalf("write .jvmrc: %v", err)
	}
	res, err = spec.ResolveFromDir(nested, cfg)
	if err != nil {
		t.Fatalf("ResolveFromDir .jvmrc unexpected error: %v", err)
	}
	if res == nil || res.SourceKind != ".jvmrc" || res.Spec.Vendor != "zulu" || res.Spec.Version != "8" {
		t.Fatalf(".jvmrc res = %+v, want .jvmrc zulu@8", res)
	}
}

// Verifies [REQ-001-02] & [REQ-SEC-02]: Malicious .jvmrc content fails closed and is never executed.
func TestReq001_02_RejectMaliciousJvmrc(t *testing.T) {
	cfg := &config.Config{SchemaVersion: 1, DefaultVendor: "temurin"}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".jvmrc"), []byte("21; echo pwned\n"), 0o644); err != nil {
		t.Fatalf("write .jvmrc: %v", err)
	}
	if _, err := spec.ResolveFromDir(dir, cfg); err == nil {
		t.Fatalf("expected error on malicious .jvmrc, got nil")
	}
}
