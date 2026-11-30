package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/h-t-a/jvm/internal/config"
)

// Verifies [REQ-001-01]: Layered config merge (embedded -> ~/.jvm/config.json -> $JVM_CONFIG -> env).
func TestReq001_01_LayeredConfigMerge(t *testing.T) {
	jvmHome := t.TempDir()
	userCfg := `{
		"schema_version": 1,
		"default_vendor": "zulu",
		"aliases": {"team-lts": "corretto@17"}
	}`
	if err := os.WriteFile(filepath.Join(jvmHome, "config.json"), []byte(userCfg), 0o600); err != nil {
		t.Fatalf("write user config: %v", err)
	}

	orgCfgPath := filepath.Join(t.TempDir(), "org-mappings.json")
	orgCfg := `{
		"schema_version": 1,
		"default_vendor": "temurin",
		"offline_mirror_only": true,
		"aliases": {"banking-core": "temurin@21"},
		"releases": [{
			"vendor": "temurin",
			"version": "21.0.10+7",
			"major": 21,
			"os": "darwin",
			"arch": "arm64",
			"url": "https://mirror.corp.example/jdk/temurin-21.tar.gz",
			"sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			"format": "tar.gz"
		}]
	}`
	if err := os.WriteFile(orgCfgPath, []byte(orgCfg), 0o600); err != nil {
		t.Fatalf("write org config: %v", err)
	}

	t.Setenv("JVM_CONFIG", orgCfgPath)
	t.Setenv("JVM_TEMURIN_MIRROR", "https://artifactory.corp.example/adoptium")

	cfg, err := config.Load(jvmHome)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.DefaultVendor != "temurin" {
		t.Fatalf("DefaultVendor = %q, want temurin", cfg.DefaultVendor)
	}
	if !cfg.OfflineMirrorOnly {
		t.Fatalf("OfflineMirrorOnly = false, want true")
	}
	if cfg.Aliases["lts"] != "temurin@21" {
		t.Fatalf("embedded alias lts missing: %#v", cfg.Aliases)
	}
	if cfg.Aliases["team-lts"] != "corretto@17" {
		t.Fatalf("user alias team-lts missing: %#v", cfg.Aliases)
	}
	if cfg.Aliases["banking-core"] != "temurin@21" {
		t.Fatalf("org alias banking-core missing: %#v", cfg.Aliases)
	}
	if cfg.Mirrors["temurin"] != "https://artifactory.corp.example/adoptium" {
		t.Fatalf("mirror override = %q, want artifactory URL", cfg.Mirrors["temurin"])
	}
	if len(cfg.Releases) != 1 {
		t.Fatalf("Releases len = %d, want 1", len(cfg.Releases))
	}
}

// Verifies [REQ-001-05] & [REQ-SEC-05]: Reject HTTP mirror URLs, embedded credentials, and missing/bad SHA-256.
func TestReqSec05_RejectInsecureConfigAndEmbeddedCreds(t *testing.T) {
	cases := []struct {
		name string
		cfg  *config.Config
	}{
		{
			name: "embedded credentials in mirror URL",
			cfg: &config.Config{
				SchemaVersion: 1,
				DefaultVendor: "temurin",
				Mirrors:       map[string]string{"temurin": "https://alice:s3cr3t@mirror.corp.example/adoptium"},
			},
		},
		{
			name: "http plaintext mirror URL",
			cfg: &config.Config{
				SchemaVersion: 1,
				DefaultVendor: "temurin",
				Mirrors:       map[string]string{"temurin": "http://mirror.corp.example/adoptium"},
			},
		},
		{
			name: "embedded credentials in manifest URL",
			cfg: &config.Config{
				SchemaVersion: 1,
				DefaultVendor: "temurin",
				ManifestURL:   "https://token@mirror.corp.example/manifest.json",
			},
		},
		{
			name: "release entry missing valid sha256",
			cfg: &config.Config{
				SchemaVersion: 1,
				DefaultVendor: "temurin",
				Releases: []config.ReleaseEntry{{
					Vendor:  "temurin",
					Version: "21.0.10+7",
					Major:   21,
					OS:      "darwin",
					Arch:    "arm64",
					URL:     "https://mirror.corp.example/jdk.tar.gz",
					SHA256:  "not-a-sha256",
					Format:  "tar.gz",
				}},
			},
		},
		{
			name: "unknown default vendor",
			cfg: &config.Config{
				SchemaVersion: 1,
				DefaultVendor: "evilvendor",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := config.Validate(tc.cfg); err == nil {
				t.Fatalf("Validate(%s) = nil, expected rejection error", tc.name)
			}
		})
	}
}
