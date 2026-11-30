package spec

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/h-t-a/jvm/internal/config"
)

const maxVersionFileBytes = 8192

var (
	rawAllowlistRe = regexp.MustCompile(`^[a-zA-Z0-9._@+-]{1,64}$`)
	versionRe      = regexp.MustCompile(`^[0-9]{1,2}([._+-][0-9a-zA-Z]+)*$`)
	leadingNumRe   = regexp.MustCompile(`^[0-9]+`)
)

// Spec is a validated, normalized JDK specifier.
type Spec struct {
	Raw     string
	Vendor  string
	Version string
	Major   int
	IsExact bool
	Alias   string
}

// String returns the canonical vendor@version identifier.
func (s Spec) String() string {
	return s.Vendor + "@" + s.Version
}

// FileResolution records a specifier resolved from .jvmrc or .java-version.
type FileResolution struct {
	Spec       Spec
	SourcePath string
	SourceKind string
}

// ValidateRaw verifies a raw version/alias token against strict allowlist rules.
func ValidateRaw(raw string) error {
	if raw == "" {
		return errors.New("version specifier is empty")
	}
	if strings.ContainsAny(raw, " \t\r\n;|&$`\\\"'<>(){}[]!*?") {
		return fmt.Errorf("version specifier %q contains disallowed characters", raw)
	}
	if !rawAllowlistRe.MatchString(raw) {
		return fmt.Errorf("version specifier %q does not match allowed pattern", raw)
	}
	if strings.Contains(raw, "..") || strings.HasPrefix(raw, ".") || strings.HasPrefix(raw, "-") {
		return fmt.Errorf("version specifier %q contains invalid path/prefix syntax", raw)
	}
	if strings.Count(raw, "@") > 1 {
		return fmt.Errorf("version specifier %q contains multiple '@' separators", raw)
	}
	return nil
}

// Parse validates and resolves a specifier string or alias using cfg.
func Parse(raw string, cfg *config.Config) (Spec, error) {
	if err := ValidateRaw(raw); err != nil {
		return Spec{}, err
	}

	defaultVendor := "temurin"
	if cfg != nil && cfg.DefaultVendor != "" {
		defaultVendor = strings.ToLower(cfg.DefaultVendor)
	}

	resolved := raw
	aliasUsed := ""
	if cfg != nil && len(cfg.Aliases) > 0 {
		for depth := 0; depth < 3; depth++ {
			next, ok := cfg.Aliases[strings.ToLower(resolved)]
			if !ok {
				break
			}
			if aliasUsed == "" {
				aliasUsed = resolved
			}
			if err := ValidateRaw(next); err != nil {
				return Spec{}, fmt.Errorf("invalid alias target %q -> %q: %w", resolved, next, err)
			}
			resolved = next
		}
	}

	vendor := defaultVendor
	ver := resolved
	if idx := strings.IndexByte(resolved, '@'); idx >= 0 {
		vendor = strings.ToLower(resolved[:idx])
		ver = resolved[idx+1:]
		if vendor == "" || !config.IsKnownVendor(vendor) {
			return Spec{}, fmt.Errorf("unknown vendor %q (allowed: %s)", vendor, strings.Join(config.KnownVendors, ", "))
		}
	}

	if !versionRe.MatchString(ver) {
		return Spec{}, fmt.Errorf("invalid JDK version %q", ver)
	}

	majorStr := leadingNumRe.FindString(ver)
	major, err := strconv.Atoi(majorStr)
	if err != nil || major <= 0 {
		return Spec{}, fmt.Errorf("invalid major version in %q", ver)
	}

	isExact := strings.ContainsAny(ver, ".+_") || strings.Contains(ver, "u")
	return Spec{
		Raw:     raw,
		Vendor:  vendor,
		Version: ver,
		Major:   major,
		IsExact: isExact,
		Alias:   aliasUsed,
	}, nil
}

// ResolveFromDir walks upward from startDir looking for .jvmrc, falling back to .java-version.
func ResolveFromDir(startDir string, cfg *config.Config) (*FileResolution, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return nil, fmt.Errorf("resolve directory %q: %w", startDir, err)
	}

	for {
		for _, kind := range []string{".jvmrc", ".java-version"} {
			candidate := filepath.Join(dir, kind)
			info, statErr := os.Stat(candidate)
			if statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					continue
				}
				return nil, fmt.Errorf("stat %s: %w", candidate, statErr)
			}
			if info.IsDir() {
				continue
			}
			if info.Size() > maxVersionFileBytes {
				return nil, fmt.Errorf("%s exceeds maximum allowed size (%d bytes)", candidate, maxVersionFileBytes)
			}
			rawToken, err := readFirstToken(candidate)
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", candidate, err)
			}
			parsed, err := Parse(rawToken, cfg)
			if err != nil {
				return nil, fmt.Errorf("invalid specifier in %s: %w", candidate, err)
			}
			return &FileResolution{
				Spec:       parsed,
				SourcePath: candidate,
				SourceKind: kind,
			}, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, nil
		}
		dir = parent
	}
}

func readFirstToken(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line, nil
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", errors.New("version file contains no specifier")
}
