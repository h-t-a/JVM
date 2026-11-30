package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Info describes the normalized target OS and CPU architecture.
type Info struct {
	OS   string // "darwin", "windows", "linux"
	Arch string // "arm64", "amd64"
}

// String formats Info as "<os>/<arch>".
func (i Info) String() string {
	return i.OS + "/" + i.Arch
}

// Current detects the running host's normalized OS and CPU architecture.
func Current() (Info, error) {
	return Normalize(runtime.GOOS, runtime.GOARCH)
}

// Normalize validates and maps OS/arch labels to canonical Go values.
func Normalize(goos, goarch string) (Info, error) {
	osNorm := strings.ToLower(strings.TrimSpace(goos))
	switch osNorm {
	case "darwin", "mac", "macos":
		osNorm = "darwin"
	case "windows", "win":
		osNorm = "windows"
	case "linux":
		osNorm = "linux"
	default:
		return Info{}, fmt.Errorf("unsupported operating system %q", goos)
	}

	archNorm := strings.ToLower(strings.TrimSpace(goarch))
	switch archNorm {
	case "arm64", "aarch64":
		archNorm = "arm64"
	case "amd64", "x86_64", "x64":
		archNorm = "amd64"
	default:
		return Info{}, fmt.Errorf("unsupported CPU architecture %q", goarch)
	}

	return Info{OS: osNorm, Arch: archNorm}, nil
}

// DefaultHome returns $JVM_HOME if set, or ~/.jvm otherwise.
func DefaultHome() (string, error) {
	if env := strings.TrimSpace(os.Getenv("JVM_HOME")); env != "" {
		return filepath.Clean(env), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".jvm"), nil
}

// JavaBinaryName returns the platform-appropriate java executable filename.
func JavaBinaryName(osName string) string {
	if strings.EqualFold(osName, "windows") {
		return "java.exe"
	}
	return "java"
}

// ResolveJavaHome finds the effective JAVA_HOME directory (containing bin/java[.exe])
// inside installRoot, automatically handling macOS Contents/Home bundles and single-root archives.
func ResolveJavaHome(installRoot string) (string, error) {
	javaBin := JavaBinaryName(runtime.GOOS)
	candidates := []string{
		filepath.Join(installRoot, "Contents", "Home"),
		installRoot,
	}

	for _, c := range candidates {
		if hasJavaBinary(c, javaBin) {
			return c, nil
		}
	}

	entries, err := os.ReadDir(installRoot)
	if err != nil {
		return "", fmt.Errorf("inspect JDK directory %s: %w", installRoot, err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, filepath.Join(installRoot, e.Name()))
		}
	}
	if len(dirs) == 1 {
		for _, c := range []string{filepath.Join(dirs[0], "Contents", "Home"), dirs[0]} {
			if hasJavaBinary(c, javaBin) {
				return c, nil
			}
		}
	}

	return "", fmt.Errorf("could not locate bin/%s under %s", javaBin, installRoot)
}

func hasJavaBinary(dir, binName string) bool {
	// Check both platform binary and cross-platform test fixtures (java / java.exe).
	for _, name := range []string{binName, "java", "java.exe"} {
		info, err := os.Stat(filepath.Join(dir, "bin", name))
		if err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
