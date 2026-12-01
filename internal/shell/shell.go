package shell

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ShellType identifies a supported interactive shell.
type ShellType string

const (
	ShellZsh        ShellType = "zsh"
	ShellBash       ShellType = "bash"
	ShellPowerShell ShellType = "powershell"
	ShellCMD        ShellType = "cmd"
)

const (
	markerStart = "# >>> jvm init >>>"
	markerEnd   = "# <<< jvm init <<<"
)

// ParseShell validates and normalizes a shell name.
func ParseShell(name string) (ShellType, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "zsh":
		return ShellZsh, nil
	case "bash":
		return ShellBash, nil
	case "powershell", "pwsh", "ps":
		return ShellPowerShell, nil
	case "cmd", "bat":
		return ShellCMD, nil
	default:
		return "", fmt.Errorf("unsupported shell %q (supported: zsh, bash, powershell, cmd)", name)
	}
}

// DetectDefaultShell selects the default shell for the current OS.
func DetectDefaultShell() ShellType {
	if runtime.GOOS == "windows" {
		return ShellPowerShell
	}
	if runtime.GOOS == "darwin" {
		return ShellZsh
	}
	if strings.Contains(strings.ToLower(os.Getenv("SHELL")), "zsh") {
		return ShellZsh
	}
	return ShellBash
}

// DeduplicatePath prepends newBinDir and ensures jvmHome/bin is present while stripping
// stale ~/.jvm/versions/*/bin and ~/.jvm/current/bin entries so PATH length stays idempotent.
func DeduplicatePath(currentPath, jvmHome, newBinDir string, pathSep rune) string {
	sep := string(pathSep)
	cleanHome := cleanForCompare(jvmHome)
	versionsPrefix := cleanForCompare(filepath.Join(jvmHome, "versions"))
	currentPrefix := cleanForCompare(filepath.Join(jvmHome, "current"))
	jvmBinDir := filepath.Join(jvmHome, "bin")

	seen := map[string]struct{}{}
	out := make([]string, 0, 16)

	addUnique := func(entry string) {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			return
		}
		key := cleanForCompare(trimmed)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}

	if newBinDir != "" {
		addUnique(newBinDir)
	}
	if jvmHome != "" {
		addUnique(jvmBinDir)
	}

	for _, entry := range strings.Split(currentPath, sep) {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		norm := cleanForCompare(trimmed)
		if cleanHome != "" {
			if strings.HasPrefix(norm, versionsPrefix+"/") || norm == versionsPrefix {
				continue
			}
			if norm == currentPrefix || strings.HasPrefix(norm, currentPrefix+"/") {
				continue
			}
		}
		addUnique(trimmed)
	}
	return strings.Join(out, sep)
}

func cleanForCompare(p string) string {
	slash := strings.TrimRight(filepath.ToSlash(filepath.Clean(p)), "/")
	if runtime.GOOS == "windows" {
		return strings.ToLower(slash)
	}
	return slash
}

// FormatUseEnv emits shell-safe JAVA_HOME and deduplicated PATH statements for immediate session switching.
func FormatUseEnv(sh ShellType, javaHome, currentPath, jvmHome string) string {
	binDir := filepath.Join(javaHome, "bin")
	switch sh {
	case ShellPowerShell:
		newPath := DeduplicatePath(currentPath, jvmHome, binDir, ';')
		return fmt.Sprintf("$env:JAVA_HOME = '%s'\n$env:PATH = '%s'\n", escapePS(javaHome), escapePS(newPath))
	case ShellCMD:
		newPath := DeduplicatePath(currentPath, jvmHome, binDir, ';')
		return fmt.Sprintf("set \"JAVA_HOME=%s\"\r\nset \"PATH=%s\"\r\n", javaHome, newPath)
	default:
		newPath := DeduplicatePath(currentPath, jvmHome, binDir, ':')
		return fmt.Sprintf("export JAVA_HOME='%s'\nexport PATH='%s'\n", escapePOSIX(javaHome), escapePOSIX(newPath))
	}
}

func escapePOSIX(s string) string {
	return strings.ReplaceAll(s, `'`, `'\''`)
}

func escapePS(s string) string {
	return strings.ReplaceAll(s, `'`, `''`)
}

// InitScript generates the thin shell wrapper snippet for sh (zsh, bash, powershell, cmd).
func InitScript(sh ShellType, jvmHome string, autoSwitch bool) (string, error) {
	switch sh {
	case ShellZsh:
		var b strings.Builder
		fmt.Fprintf(&b, "export JVM_HOME='%s'\n", escapePOSIX(jvmHome))
		b.WriteString("case \":$PATH:\" in\n")
		b.WriteString("  *\":$JVM_HOME/bin:\"*) ;;\n")
		b.WriteString("  *) export PATH=\"$JVM_HOME/bin:$PATH\" ;;\n")
		b.WriteString("esac\n")
		b.WriteString("if [ -d \"$JVM_HOME/current/bin\" ]; then\n")
		b.WriteString("  export JAVA_HOME=\"$JVM_HOME/current\"\n")
		b.WriteString("  case \":$PATH:\" in\n")
		b.WriteString("    *\":$JVM_HOME/current/bin:\"*) ;;\n")
		b.WriteString("    *) export PATH=\"$JVM_HOME/current/bin:$PATH\" ;;\n")
		b.WriteString("  esac\n")
		b.WriteString("fi\n")
		b.WriteString("jvm() {\n")
		b.WriteString("  if [ \"$1\" = \"use\" ]; then\n")
		b.WriteString("    shift\n")
		b.WriteString("    local _jvm_env\n")
		b.WriteString("    _jvm_env=\"$(command \"$JVM_HOME/bin/jvm\" __env zsh use \"$@\")\" || return $?\n")
		b.WriteString("    eval \"$_jvm_env\"\n")
		b.WriteString("  else\n")
		b.WriteString("    command \"$JVM_HOME/bin/jvm\" \"$@\"\n")
		b.WriteString("  fi\n")
		b.WriteString("}\n")
		if autoSwitch {
			b.WriteString("_jvm_auto_use() {\n")
			b.WriteString("  if [ -f .jvmrc ] || [ -f .java-version ]; then\n")
			b.WriteString("    local _jvm_env\n")
			b.WriteString("    _jvm_env=\"$(command \"$JVM_HOME/bin/jvm\" __env zsh use --quiet 2>/dev/null)\" && eval \"$_jvm_env\"\n")
			b.WriteString("  fi\n")
			b.WriteString("}\n")
			b.WriteString("autoload -U add-zsh-hook 2>/dev/null && add-zsh-hook chpwd _jvm_auto_use\n")
		}
		return b.String(), nil

	case ShellBash:
		var b strings.Builder
		fmt.Fprintf(&b, "export JVM_HOME='%s'\n", escapePOSIX(jvmHome))
		b.WriteString("case \":$PATH:\" in\n")
		b.WriteString("  *\":$JVM_HOME/bin:\"*) ;;\n")
		b.WriteString("  *) export PATH=\"$JVM_HOME/bin:$PATH\" ;;\n")
		b.WriteString("esac\n")
		b.WriteString("if [ -d \"$JVM_HOME/current/bin\" ]; then\n")
		b.WriteString("  export JAVA_HOME=\"$JVM_HOME/current\"\n")
		b.WriteString("  case \":$PATH:\" in\n")
		b.WriteString("    *\":$JVM_HOME/current/bin:\"*) ;;\n")
		b.WriteString("    *) export PATH=\"$JVM_HOME/current/bin:$PATH\" ;;\n")
		b.WriteString("  esac\n")
		b.WriteString("fi\n")
		b.WriteString("jvm() {\n")
		b.WriteString("  if [ \"$1\" = \"use\" ]; then\n")
		b.WriteString("    shift\n")
		b.WriteString("    local _jvm_env\n")
		b.WriteString("    _jvm_env=\"$(command \"$JVM_HOME/bin/jvm\" __env bash use \"$@\")\" || return $?\n")
		b.WriteString("    eval \"$_jvm_env\"\n")
		b.WriteString("  else\n")
		b.WriteString("    command \"$JVM_HOME/bin/jvm\" \"$@\"\n")
		b.WriteString("  fi\n")
		b.WriteString("}\n")
		if autoSwitch {
			b.WriteString("_jvm_auto_use() {\n")
			b.WriteString("  if [ \"$PWD\" != \"${_JVM_LAST_PWD:-}\" ]; then\n")
			b.WriteString("    _JVM_LAST_PWD=\"$PWD\"\n")
			b.WriteString("    if [ -f .jvmrc ] || [ -f .java-version ]; then\n")
			b.WriteString("      local _jvm_env\n")
			b.WriteString("      _jvm_env=\"$(command \"$JVM_HOME/bin/jvm\" __env bash use --quiet 2>/dev/null)\" && eval \"$_jvm_env\"\n")
			b.WriteString("    fi\n")
			b.WriteString("  fi\n")
			b.WriteString("}\n")
			b.WriteString("PROMPT_COMMAND=\"_jvm_auto_use${PROMPT_COMMAND:+; $PROMPT_COMMAND}\"\n")
		}
		return b.String(), nil

	case ShellPowerShell:
		var b strings.Builder
		fmt.Fprintf(&b, "$env:JVM_HOME = '%s'\n", escapePS(jvmHome))
		b.WriteString("$__jvmBin = Join-Path $env:JVM_HOME 'bin'\n")
		b.WriteString("$__jvmCur = Join-Path $env:JVM_HOME 'current'\n")
		b.WriteString("if (-not ($env:PATH -split ';' | Where-Object { $_ -ieq $__jvmBin })) { $env:PATH = \"$__jvmBin;$env:PATH\" }\n")
		b.WriteString("if (Test-Path (Join-Path $__jvmCur 'bin')) {\n")
		b.WriteString("  $env:JAVA_HOME = $__jvmCur\n")
		b.WriteString("  $__jvmCurBin = Join-Path $__jvmCur 'bin'\n")
		b.WriteString("  if (-not ($env:PATH -split ';' | Where-Object { $_ -ieq $__jvmCurBin })) { $env:PATH = \"$__jvmCurBin;$env:PATH\" }\n")
		b.WriteString("}\n")
		b.WriteString("function jvm {\n")
		b.WriteString("  $exe = Join-Path $env:JVM_HOME 'bin\\jvm.exe'\n")
		b.WriteString("  if ($args.Count -ge 1 -and $args[0] -eq 'use') {\n")
		b.WriteString("    $rest = if ($args.Count -gt 1) { $args[1..($args.Count - 1)] } else { @() }\n")
		b.WriteString("    $out = & $exe __env powershell use @rest\n")
		b.WriteString("    if ($LASTEXITCODE -eq 0 -and $out) { Invoke-Expression ($out -join \"`n\") }\n")
		b.WriteString("  } else {\n")
		b.WriteString("    & $exe @args\n")
		b.WriteString("  }\n")
		b.WriteString("}\n")
		if autoSwitch {
			b.WriteString("$script:__jvmLastDir = ''\n")
			b.WriteString("function global:Invoke-JvmAutoUse {\n")
			b.WriteString("  $cur = (Get-Location).Path\n")
			b.WriteString("  if ($cur -ne $script:__jvmLastDir) {\n")
			b.WriteString("    $script:__jvmLastDir = $cur\n")
			b.WriteString("    if ((Test-Path '.jvmrc') -or (Test-Path '.java-version')) {\n")
			b.WriteString("      $exe = Join-Path $env:JVM_HOME 'bin\\jvm.exe'\n")
			b.WriteString("      $out = & $exe __env powershell use --quiet 2>$null\n")
			b.WriteString("      if ($LASTEXITCODE -eq 0 -and $out) { Invoke-Expression ($out -join \"`n\") }\n")
			b.WriteString("    }\n")
			b.WriteString("  }\n")
			b.WriteString("}\n")
			b.WriteString("if (-not (Test-Path Function:\\global:__jvmOrigPrompt)) {\n")
			b.WriteString("  Copy-Item Function:\\prompt Function:\\global:__jvmOrigPrompt -ErrorAction SilentlyContinue\n")
			b.WriteString("}\n")
			b.WriteString("function global:prompt {\n")
			b.WriteString("  Invoke-JvmAutoUse\n")
			b.WriteString("  if (Test-Path Function:\\global:__jvmOrigPrompt) {\n")
			b.WriteString("    & global:__jvmOrigPrompt\n")
			b.WriteString("  } else {\n")
			b.WriteString("    \"PS $($executionContext.SessionState.Path.CurrentLocation)$('>' * ($nestedPromptLevel + 1)) \"\n")
			b.WriteString("  }\n")
			b.WriteString("}\n")
		}
		return b.String(), nil

	case ShellCMD:
		// Thin CMD wrapper placed in %USERPROFILE%\.jvm\bin\jvm.cmd.
		// Deliberately avoids setlocal around the final env assignments so JAVA_HOME & PATH update in the caller shell.
		return strings.Join([]string{
			"@echo off",
			`if /i "%~1"=="use" goto :jvm_use`,
			`"%~dp0jvm.exe" %*`,
			`exit /b %ERRORLEVEL%`,
			`:jvm_use`,
			`for /f "usebackq delims=" %%L in (` + "`" + `"%~dp0jvm.exe" __env cmd %*` + "`" + `) do (`,
			`    %%L`,
			`)`,
			`exit /b %ERRORLEVEL%`,
			"",
		}, "\r\n"), nil

	default:
		return "", fmt.Errorf("unsupported shell %q", sh)
	}
}

// DefaultProfilePath resolves the default shell profile path for sh.
func DefaultProfilePath(sh ShellType, jvmHome string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch sh {
	case ShellZsh:
		return filepath.Join(home, ".zshrc"), nil
	case ShellBash:
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, ".bash_profile"), nil
		}
		return filepath.Join(home, ".bashrc"), nil
	case ShellPowerShell:
		// Standard Windows PowerShell / PowerShell 7 user profile location.
		return filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1"), nil
	case ShellCMD:
		return filepath.Join(jvmHome, "bin", "jvm.cmd"), nil
	default:
		return "", fmt.Errorf("unsupported shell %q", sh)
	}
}

// ApplyInit idempotently writes shell integration to profilePath (and updates Windows HKCU env if on Windows).
func ApplyInit(sh ShellType, jvmHome, profilePath string, autoSwitch bool) (string, error) {
	if profilePath == "" {
		var err error
		profilePath, err = DefaultProfilePath(sh, jvmHome)
		if err != nil {
			return "", err
		}
	}

	script, err := InitScript(sh, jvmHome, autoSwitch)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(profilePath), 0o755); err != nil {
		return "", fmt.Errorf("create profile dir: %w", err)
	}

	if sh == ShellCMD {
		if err := os.WriteFile(profilePath, []byte(script), 0o755); err != nil {
			return "", fmt.Errorf("write %s: %w", profilePath, err)
		}
		if err := applyPlatformUserEnv(jvmHome); err != nil {
			return profilePath, err
		}
		return profilePath, nil
	}

	block := fmt.Sprintf("%s\n%s%s\n", markerStart, script, markerEnd)

	existingBytes, err := os.ReadFile(profilePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read profile %s: %w", profilePath, err)
	}
	existing := string(existingBytes)
	updated := upsertMarkerBlock(existing, block)

	if err := os.WriteFile(profilePath, []byte(updated), 0o644); err != nil {
		return "", fmt.Errorf("write profile %s: %w", profilePath, err)
	}

	if err := applyPlatformUserEnv(jvmHome); err != nil {
		return profilePath, err
	}
	return profilePath, nil
}

func upsertMarkerBlock(existing, block string) string {
	startIdx := strings.Index(existing, markerStart)
	endIdx := strings.Index(existing, markerEnd)
	if startIdx >= 0 && endIdx > startIdx {
		afterEnd := endIdx + len(markerEnd)
		if afterEnd < len(existing) && existing[afterEnd] == '\n' {
			afterEnd++
		}
		return existing[:startIdx] + block + existing[afterEnd:]
	}
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		existing += "\n"
	}
	if existing != "" {
		existing += "\n"
	}
	return existing + block
}
