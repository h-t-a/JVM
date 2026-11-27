package vendor_test

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/spec"
	"github.com/h-t-a/jvm/internal/vendor"
)

func testTLSClient(t *testing.T, srv *httptest.Server) *download.Client {
	t.Helper()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write ca: %v", err)
	}
	c, err := download.NewClient(download.Options{CACertPath: caPath})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

// Verifies [REQ-001-04]: Multi-vendor metadata fetching and local TTL caching.
func TestReq001_04_MultiVendorFetchAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/v3/assets/feature_releases/"):
			_, _ = w.Write([]byte(`[{
				"version_data": {"major": 21, "semver": "21.0.10+7"},
				"binaries": [{
					"os": "mac",
					"architecture": "aarch64",
					"image_type": "jdk",
					"package": {
						"link": "https://mirror.example/temurin-21.tar.gz",
						"checksum": "1111111111111111111111111111111111111111111111111111111111111111",
						"name": "OpenJDK21U-jdk_aarch64_mac_hotspot_21.0.10_7.tar.gz"
					}
				}]
			}]`))
		case strings.Contains(r.URL.Path, "/metadata/v1/zulu/packages"):
			_, _ = w.Write([]byte(`[{
				"java_version": [8, 0, 482],
				"distro_version": [8, 84, 0, 15],
				"download_url": "https://mirror.example/zulu-8.tar.gz",
				"sha256_hash": "2222222222222222222222222222222222222222222222222222222222222222",
				"name": "zulu8.84.0.15-ca-jdk8.0.482-macosx_aarch64.tar.gz"
			}]`))
		case strings.Contains(r.URL.Path, "/corretto-downloads/latest_links/indexmap_with_checksum.json"):
			_, _ = w.Write([]byte(`{
				"macos": {
					"aarch64": {
						"jdk": {
							"17": {
								"tar.gz": {
									"resource": "/downloads/resources/17.0.13.11.1/amazon-corretto-17.0.13.11.1-macosx-aarch64.tar.gz",
									"checksum_sha256": "3333333333333333333333333333333333333333333333333333333333333333"
								}
							}
						}
					}
				}
			}`))
		case strings.Contains(r.URL.Path, "/repos/graalvm/graalvm-ce-builds/releases"):
			_, _ = w.Write([]byte(`[{
				"tag_name": "jdk-21.0.2",
				"prerelease": false,
				"draft": false,
				"assets": [
					{
						"name": "graalvm-community-jdk-21.0.2_macos-aarch64_bin.tar.gz",
						"browser_download_url": "` + "https://" + r.Host + `/dl/graalvm.tar.gz"
					},
					{
						"name": "graalvm-community-jdk-21.0.2_macos-aarch64_bin.tar.gz.sha256",
						"browser_download_url": "` + "https://" + r.Host + `/dl/graalvm.tar.gz.sha256"
					}
				]
			}]`))
		case r.URL.Path == "/dl/graalvm.tar.gz.sha256":
			_, _ = w.Write([]byte("4444444444444444444444444444444444444444444444444444444444444444  graalvm.tar.gz\n"))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		SchemaVersion:   1,
		DefaultVendor:   "temurin",
		CacheTTLSeconds: 3600,
		Mirrors: map[string]string{
			"temurin":  srv.URL,
			"zulu":     srv.URL,
			"corretto": srv.URL,
			"graalvm":  srv.URL,
		},
	}
	cacheDir := t.TempDir()
	reg := vendor.NewRegistry(cfg, testTLSClient(t, srv), cacheDir)
	p := platform.Info{OS: "darwin", Arch: "arm64"}

	rels, err := reg.ListRemote(context.Background(), "temurin", p, false)
	if err != nil {
		t.Fatalf("ListRemote temurin error: %v", err)
	}
	if len(rels) == 0 || rels[0].Major != 21 || rels[0].Vendor != "temurin" {
		t.Fatalf("unexpected temurin releases: %+v", rels)
	}
	firstHits := hits.Load()

	// Second call must hit local disk cache with zero new HTTP requests.
	rels2, err := reg.ListRemote(context.Background(), "temurin", p, false)
	if err != nil {
		t.Fatalf("ListRemote cached error: %v", err)
	}
	if len(rels2) != len(rels) || hits.Load() != firstHits {
		t.Fatalf("expected cache hit with zero extra HTTP requests: hits before=%d after=%d", firstHits, hits.Load())
	}

	// Zulu 8, Corretto 17, and GraalVM 21 on darwin/arm64 resolve cleanly.
	zuluRels, err := reg.ListRemote(context.Background(), "zulu", p, false)
	if err != nil || len(zuluRels) == 0 || zuluRels[0].Major != 8 {
		t.Fatalf("zulu ListRemote = %+v, err=%v", zuluRels, err)
	}
	correttoRels, err := reg.ListRemote(context.Background(), "corretto", p, false)
	if err != nil || len(correttoRels) == 0 || correttoRels[0].Major != 17 {
		t.Fatalf("corretto ListRemote = %+v, err=%v", correttoRels, err)
	}
	graalRels, err := reg.ListRemote(context.Background(), "graalvm", p, false)
	if err != nil || len(graalRels) == 0 || graalRels[0].Major != 21 {
		t.Fatalf("graalvm ListRemote = %+v, err=%v", graalRels, err)
	}
}

// Verifies [REQ-001-03]: Apple Silicon missing native arm64 build (e.g. temurin@8) returns actionable native vendor hint.
func TestReq001_03_AppleSiliconMissingArm64Hint(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	cfg := &config.Config{
		SchemaVersion:   1,
		DefaultVendor:   "temurin",
		CacheTTLSeconds: 60,
		Mirrors:         map[string]string{"temurin": srv.URL},
	}
	reg := vendor.NewRegistry(cfg, testTLSClient(t, srv), t.TempDir())
	s := spec.Spec{Vendor: "temurin", Version: "8", Major: 8}
	_, err := reg.Resolve(context.Background(), s, platform.Info{OS: "darwin", Arch: "arm64"}, true)
	if err == nil {
		t.Fatalf("expected error when temurin@8 has no darwin/arm64 release")
	}
	if !strings.Contains(err.Error(), "zulu@8") || !strings.Contains(err.Error(), "corretto@8") {
		t.Fatalf("error %q should recommend native open-source arm64 vendors (zulu@8 / corretto@8)", err.Error())
	}
}
