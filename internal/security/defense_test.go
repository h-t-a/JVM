package security_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/spec"
)

// Verifies [REQ-001-10] & [REQ-SEC-05]: Secrets/tokens are redacted from error/log messages.
func TestReqSec05_TokenRedaction(t *testing.T) {
	secret := "corp_secret_token_987654321"
	redacted := download.RedactSecret("request failed with Bearer "+secret+" on host", secret)
	if strings.Contains(redacted, secret) {
		t.Fatalf("secret leaked in redacted output: %q", redacted)
	}
	if !strings.Contains(redacted, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in %q", redacted)
	}
}

// Verifies [REQ-001-10] & [REQ-SEC-02]: Oversized or metacharacter-laden .jvmrc files fail closed.
func TestReqSec02_OversizedJvmrcRejected(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("a", 16384)
	if err := os.WriteFile(filepath.Join(dir, ".jvmrc"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{SchemaVersion: 1, DefaultVendor: "temurin"}
	if _, err := spec.ResolveFromDir(dir, cfg); err == nil {
		t.Fatalf("expected oversized .jvmrc to be rejected")
	}
}
