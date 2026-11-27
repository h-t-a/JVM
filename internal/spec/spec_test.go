package spec_test

import (
	"testing"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/spec"
)

// Verifies [REQ-001-01]: Flexible [vendor@]version + alias parsing with temurin default.
func TestReq001_01_ParseSpecAndAliases(t *testing.T) {
	cfg := &config.Config{
		SchemaVersion: 1,
		DefaultVendor: "temurin",
		Aliases: map[string]string{
			"lts":          "temurin@21",
			"banking-core": "corretto@17.0.13",
		},
	}

	cases := []struct {
		raw        string
		wantVendor string
		wantVer    string
		wantMajor  int
		wantExact  bool
	}{
		{"21", "temurin", "21", 21, false},
		{"8", "temurin", "8", 8, false},
		{"17.0.13", "temurin", "17.0.13", 17, true},
		{"zulu@8", "zulu", "8", 8, false},
		{"corretto@17", "corretto", "17", 17, false},
		{"graalvm@21.0.5", "graalvm", "21.0.5", 21, true},
		{"lts", "temurin", "21", 21, false},
		{"banking-core", "corretto", "17.0.13", 17, true},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := spec.Parse(tc.raw, cfg)
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tc.raw, err)
			}
			if got.Vendor != tc.wantVendor || got.Version != tc.wantVer || got.Major != tc.wantMajor || got.IsExact != tc.wantExact {
				t.Fatalf("Parse(%q) = %+v, want vendor=%s ver=%s major=%d exact=%v",
					tc.raw, got, tc.wantVendor, tc.wantVer, tc.wantMajor, tc.wantExact)
			}
		})
	}
}

// Verifies [REQ-SEC-02]: Benign negative test rejecting injection/traversal payloads in specifiers.
func TestReqSec02_RejectMaliciousSpecifiers(t *testing.T) {
	cfg := &config.Config{SchemaVersion: 1, DefaultVendor: "temurin"}
	badInputs := []string{
		"",
		"   ",
		"../../etc/passwd",
		"21;rm -rf /",
		"21|whoami",
		"21&calc.exe",
		"$(id)",
		"`uname`",
		"temurin@21\nexport PATH=/tmp",
		"unknown@21",
		"temurin@21@22",
		"-21",
		".21",
	}
	for _, bad := range badInputs {
		if _, err := spec.Parse(bad, cfg); err == nil {
			t.Fatalf("Parse(%q) = nil error, want strict rejection", bad)
		}
	}
}
