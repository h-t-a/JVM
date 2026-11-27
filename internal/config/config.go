package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	configassets "github.com/h-t-a/jvm/config"
)

// KnownVendors lists supported open-source JDK vendors.
var KnownVendors = []string{"temurin", "zulu", "corretto", "graalvm"}

var sha256Regex = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

// ReleaseEntry defines a pinned JDK entry inside an enterprise manifest or jdk-mappings.json.
type ReleaseEntry struct {
	Vendor  string `json:"vendor"`
	Version string `json:"version"`
	Major   int    `json:"major"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Format  string `json:"format"`
}

// Config is the merged runtime configuration for jvm.
type Config struct {
	SchemaVersion     int               `json:"schema_version"`
	DefaultVendor     string            `json:"default_vendor"`
	OfflineMirrorOnly bool              `json:"offline_mirror_only"`
	CacheTTLSeconds   int               `json:"cache_ttl_seconds"`
	Aliases           map[string]string `json:"aliases"`
	Mirrors           map[string]string `json:"mirrors"`
	ManifestURL       string            `json:"manifest_url"`
	Releases          []ReleaseEntry    `json:"releases"`
}

type rawConfig struct {
	SchemaVersion     *int              `json:"schema_version"`
	DefaultVendor     *string           `json:"default_vendor"`
	OfflineMirrorOnly *bool             `json:"offline_mirror_only"`
	CacheTTLSeconds   *int              `json:"cache_ttl_seconds"`
	Aliases           map[string]string `json:"aliases"`
	Mirrors           map[string]string `json:"mirrors"`
	ManifestURL       *string           `json:"manifest_url"`
	Releases          []ReleaseEntry    `json:"releases"`
}

// IsKnownVendor reports whether vendor is a supported open-source JDK vendor.
func IsKnownVendor(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, kv := range KnownVendors {
		if kv == v {
			return true
		}
	}
	return false
}

// IsValidSHA256 reports whether s is a valid 64-character hex SHA-256 digest.
func IsValidSHA256(s string) bool {
	return sha256Regex.MatchString(strings.TrimSpace(s))
}

// ValidateHTTPSURL enforces HTTPS scheme and rejects embedded credentials.
func ValidateHTTPSURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("insecure URL scheme %q (HTTPS required)", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("URL %q missing host", raw)
	}
	if u.User != nil {
		return errors.New("embedded credentials in URL are forbidden; use JVM_MIRROR_TOKEN or .netrc")
	}
	return nil
}

// Load merges embedded defaults, <jvmHome>/config.json, $JVM_CONFIG, and env overrides.
func Load(jvmHome string) (*Config, error) {
	cfg := &Config{
		SchemaVersion:   1,
		DefaultVendor:   "temurin",
		CacheTTLSeconds: 3600,
		Aliases:         map[string]string{},
		Mirrors:         map[string]string{},
	}

	if err := mergeJSON(cfg, configassets.DefaultMappingsJSON); err != nil {
		return nil, fmt.Errorf("parse embedded jdk-mappings.json: %w", err)
	}

	if jvmHome != "" {
		userPath := filepath.Join(jvmHome, "config.json")
		if data, err := os.ReadFile(userPath); err == nil {
			if err := mergeJSON(cfg, data); err != nil {
				return nil, fmt.Errorf("parse user config %s: %w", userPath, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read user config %s: %w", userPath, err)
		}
	}

	if envCfgPath := strings.TrimSpace(os.Getenv("JVM_CONFIG")); envCfgPath != "" {
		data, err := os.ReadFile(envCfgPath)
		if err != nil {
			return nil, fmt.Errorf("read JVM_CONFIG %s: %w", envCfgPath, err)
		}
		if err := mergeJSON(cfg, data); err != nil {
			return nil, fmt.Errorf("parse JVM_CONFIG %s: %w", envCfgPath, err)
		}
	}

	applyEnvOverrides(cfg)

	if err := Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func mergeJSON(dst *Config, data []byte) error {
	var rc rawConfig
	if err := json.Unmarshal(data, &rc); err != nil {
		return err
	}
	if rc.SchemaVersion != nil {
		dst.SchemaVersion = *rc.SchemaVersion
	}
	if rc.DefaultVendor != nil && strings.TrimSpace(*rc.DefaultVendor) != "" {
		dst.DefaultVendor = strings.ToLower(strings.TrimSpace(*rc.DefaultVendor))
	}
	if rc.OfflineMirrorOnly != nil {
		dst.OfflineMirrorOnly = *rc.OfflineMirrorOnly
	}
	if rc.CacheTTLSeconds != nil {
		dst.CacheTTLSeconds = *rc.CacheTTLSeconds
	}
	if rc.ManifestURL != nil {
		dst.ManifestURL = strings.TrimSpace(*rc.ManifestURL)
	}
	for k, v := range rc.Aliases {
		dst.Aliases[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	for k, v := range rc.Mirrors {
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		if val != "" {
			dst.Mirrors[key] = strings.TrimRight(val, "/")
		} else if _, exists := dst.Mirrors[key]; !exists {
			dst.Mirrors[key] = ""
		}
	}
	if len(rc.Releases) > 0 {
		dst.Releases = append(dst.Releases, rc.Releases...)
	}
	return nil
}

func applyEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("JVM_DEFAULT_VENDOR")); v != "" {
		cfg.DefaultVendor = strings.ToLower(v)
	}
	if v := strings.TrimSpace(os.Getenv("JVM_OFFLINE_MIRROR_ONLY")); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes":
			cfg.OfflineMirrorOnly = true
		case "0", "false", "no":
			cfg.OfflineMirrorOnly = false
		}
	}
	if v := strings.TrimSpace(os.Getenv("JVM_MANIFEST_URL")); v != "" {
		cfg.ManifestURL = v
	}
	envMirrors := map[string]string{
		"temurin":  "JVM_TEMURIN_MIRROR",
		"zulu":     "JVM_ZULU_MIRROR",
		"corretto": "JVM_CORRETTO_MIRROR",
		"graalvm":  "JVM_GRAALVM_MIRROR",
	}
	for vendor, envKey := range envMirrors {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			cfg.Mirrors[vendor] = strings.TrimRight(v, "/")
		}
	}
}

// Validate checks schema integrity, vendor allowlists, HTTPS URLs, and SHA-256 digests.
func Validate(cfg *Config) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	if cfg.SchemaVersion != 1 {
		return fmt.Errorf("unsupported config schema_version %d (expected 1)", cfg.SchemaVersion)
	}
	if !IsKnownVendor(cfg.DefaultVendor) {
		return fmt.Errorf("unsupported default_vendor %q (allowed: %s)", cfg.DefaultVendor, strings.Join(KnownVendors, ", "))
	}
	if cfg.CacheTTLSeconds < 0 {
		return fmt.Errorf("cache_ttl_seconds must be >= 0, got %d", cfg.CacheTTLSeconds)
	}
	if cfg.ManifestURL != "" {
		if err := ValidateHTTPSURL(cfg.ManifestURL); err != nil {
			return fmt.Errorf("manifest_url: %w", err)
		}
	}
	for vendor, mirrorURL := range cfg.Mirrors {
		if !IsKnownVendor(vendor) {
			return fmt.Errorf("unknown vendor %q in mirrors", vendor)
		}
		if strings.TrimSpace(mirrorURL) != "" {
			if err := ValidateHTTPSURL(mirrorURL); err != nil {
				return fmt.Errorf("mirror %q: %w", vendor, err)
			}
		}
	}
	for i, r := range cfg.Releases {
		if !IsKnownVendor(r.Vendor) {
			return fmt.Errorf("releases[%d]: unknown vendor %q", i, r.Vendor)
		}
		if strings.TrimSpace(r.Version) == "" || r.Major <= 0 {
			return fmt.Errorf("releases[%d]: invalid version/major", i)
		}
		if r.OS != "darwin" && r.OS != "windows" && r.OS != "linux" {
			return fmt.Errorf("releases[%d]: unsupported os %q", i, r.OS)
		}
		if r.Arch != "arm64" && r.Arch != "amd64" {
			return fmt.Errorf("releases[%d]: unsupported arch %q", i, r.Arch)
		}
		if err := ValidateHTTPSURL(r.URL); err != nil {
			return fmt.Errorf("releases[%d]: %w", i, err)
		}
		if !IsValidSHA256(r.SHA256) {
			return fmt.Errorf("releases[%d]: missing or invalid 64-char hex sha256", i)
		}
		if r.Format != "tar.gz" && r.Format != "zip" {
			return fmt.Errorf("releases[%d]: unsupported format %q (expected tar.gz or zip)", i, r.Format)
		}
	}
	return nil
}
