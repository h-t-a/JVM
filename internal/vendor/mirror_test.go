package vendor_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/spec"
	"github.com/h-t-a/jvm/internal/vendor"
)

// Verifies [REQ-001-05]: Air-gapped offline_mirror_only mode resolves exclusively from enterprise manifest with zero public calls.
func TestReq001_05_AirGappedManifestMode(t *testing.T) {
	var upstreamHits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		http.Error(w, "should not be called", http.StatusForbidden)
	}))
	defer srv.Close()

	cfg := &config.Config{
		SchemaVersion:     1,
		DefaultVendor:     "temurin",
		OfflineMirrorOnly: true,
		CacheTTLSeconds:   3600,
		Mirrors:           map[string]string{"temurin": srv.URL},
		Releases: []config.ReleaseEntry{{
			Vendor:  "temurin",
			Version: "21.0.10+7",
			Major:   21,
			OS:      "windows",
			Arch:    "amd64",
			URL:     "https://nexus.corp.internal/jdk/temurin-21.0.10.zip",
			SHA256:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Format:  "zip",
		}},
	}

	reg := vendor.NewRegistry(cfg, testTLSClient(t, srv), t.TempDir())
	rel, err := reg.Resolve(context.Background(), spec.Spec{Vendor: "temurin", Version: "21", Major: 21}, platform.Info{OS: "windows", Arch: "amd64"}, false)
	if err != nil {
		t.Fatalf("air-gapped Resolve error: %v", err)
	}
	if rel.URL != "https://nexus.corp.internal/jdk/temurin-21.0.10.zip" {
		t.Fatalf("unexpected URL: %q", rel.URL)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("air-gapped mode contacted upstream (%d hits)", upstreamHits.Load())
	}
}
