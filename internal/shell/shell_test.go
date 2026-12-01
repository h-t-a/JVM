package shell_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/h-t-a/jvm/internal/shell"
)

// Verifies [REQ-001-07] & [REQ-SEC-06]: DeduplicatePath keeps PATH length idempotent across repeated switches.
func TestReq001_07_And_ReqSec06_PathDeduplicationIdempotent(t *testing.T) {
	jvmHome := "/Users/dev/.jvm"
	basePath := "/usr/local/bin:/usr/bin:/bin"
	p := basePath

	for i := 0; i < 10; i++ {
		p = shell.DeduplicatePath(p, jvmHome, "/Users/dev/.jvm/versions/temurin-21/bin", ':')
		p = shell.DeduplicatePath(p, jvmHome, "/Users/dev/.jvm/versions/zulu-8/bin", ':')
	}

	parts := strings.Split(p, ":")
	if parts[0] != "/Users/dev/.jvm/versions/zulu-8/bin" {
		t.Fatalf("first PATH entry = %q, want zulu-8/bin", parts[0])
	}
	if strings.Contains(p, "temurin-21") {
		t.Fatalf("stale JDK bin entry leaked in PATH: %q", p)
	}
	// Expected entries: zulu-8/bin, .jvm/bin, /usr/local/bin, /usr/bin, /bin -> 5 entries
	if len(parts) != 5 {
		t.Fatalf("PATH grew unexpectedly (%d entries): %q", len(parts), p)
	}
}

// Verifies [REQ-001-09]: Shell init scripts (zsh, powershell, cmd) and idempotent profile application.
func TestReq001_09_InitScriptsAndIdempotentApply(t *testing.T) {
	jvmHome := filepath.Join(t.TempDir(), ".jvm")

	for _, sh := range []shell.ShellType{shell.ShellZsh, shell.ShellPowerShell, shell.ShellCMD} {
		script, err := shell.InitScript(sh, jvmHome, true)
		if err != nil {
			t.Fatalf("InitScript(%s) error: %v", sh, err)
		}
		if strings.TrimSpace(script) == "" {
			t.Fatalf("InitScript(%s) returned empty output", sh)
		}
		// Never emit setx /M anywhere!
		if strings.Contains(strings.ToLower(script), "setx") {
			t.Fatalf("InitScript(%s) must never use setx: %s", sh, script)
		}
	}

	// Applying zsh init twice must remain idempotent (single marker block).
	profile := filepath.Join(t.TempDir(), ".zshrc")
	if err := os.WriteFile(profile, []byte("# existing user zshrc\nexport EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := shell.ApplyInit(shell.ShellZsh, jvmHome, profile, true); err != nil {
		t.Fatalf("first ApplyInit error: %v", err)
	}
	if _, err := shell.ApplyInit(shell.ShellZsh, jvmHome, profile, true); err != nil {
		t.Fatalf("second ApplyInit error: %v", err)
	}
	contentBytes, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	content := string(contentBytes)
	if strings.Count(content, "# >>> jvm init >>>") != 1 {
		t.Fatalf("expected exactly 1 jvm init marker block, got:\n%s", content)
	}
	if !strings.Contains(content, "export EDITOR=vim") {
		t.Fatalf("existing user profile content was lost")
	}
}

// Verifies [REQ-002-04]: PowerShell --auto mode idempotently wraps global:prompt to invoke Invoke-JvmAutoUse.
func TestReq002_04_PowerShellAutoWrapsPrompt(t *testing.T) {
	script, err := shell.InitScript(shell.ShellPowerShell, `C:\Users\dev\.jvm`, true)
	if err != nil {
		t.Fatalf("InitScript powershell --auto error: %v", err)
	}
	if !strings.Contains(script, "function global:Invoke-JvmAutoUse") {
		t.Fatalf("missing Invoke-JvmAutoUse in PowerShell --auto script:\n%s", script)
	}
	if !strings.Contains(script, "function global:prompt") || !strings.Contains(script, "__jvmOrigPrompt") {
		t.Fatalf("PowerShell --auto script did not wrap global:prompt idempotently:\n%s", script)
	}
}
