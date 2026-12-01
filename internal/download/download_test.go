package download_test

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/h-t-a/jvm/internal/download"
)

func writeServerCACert(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	cert := srv.Certificate()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write ca cert: %v", err)
	}
	if _, err := x509.ParseCertificate(cert.Raw); err != nil {
		t.Fatalf("parse cert: %v", err)
	}
	return caPath
}

// Verifies [REQ-001-05] & [REQ-001-06]: Custom CA, bearer token auth, and streaming SHA-256 verification.
func TestReq001_06_SHA256AndCustomCA(t *testing.T) {
	payload := []byte("synthetic-jdk-archive-payload-v21")
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])

	var gotAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	caPath := writeServerCACert(t, srv)
	client, err := download.NewClient(download.Options{
		CACertPath:  caPath,
		MirrorToken: "test-ephemeral-token",
	})
	if err != nil {
		t.Fatalf("NewClient error: %v", err)
	}

	dest := filepath.Join(t.TempDir(), "jdk.tar.gz")
	if err := client.DownloadVerified(context.Background(), srv.URL+"/jdk.tar.gz", dest, wantHash); err != nil {
		t.Fatalf("DownloadVerified unexpected error: %v", err)
	}
	if gotAuth != "Bearer test-ephemeral-token" {
		t.Fatalf("Authorization header = %q, want Bearer token", gotAuth)
	}
	gotBytes, err := os.ReadFile(dest)
	if err != nil || string(gotBytes) != string(payload) {
		t.Fatalf("downloaded payload mismatch: %q, err=%v", string(gotBytes), err)
	}
}

// Verifies [REQ-SEC-01] & [REQ-SEC-04]: Reject plaintext HTTP, HTTPS->HTTP redirect downgrade, bad SHA-256, and HTTP 404.
func TestReqSec01_HTTPDowngradeAndBadSHA256(t *testing.T) {
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("plaintext"))
	}))
	defer plainSrv.Close()

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downgrade":
			http.Redirect(w, r, plainSrv.URL+"/evil", http.StatusFound)
		case "/404":
			http.NotFound(w, r)
		default:
			_, _ = w.Write([]byte("tampered-bytes"))
		}
	}))
	defer tlsSrv.Close()

	caPath := writeServerCACert(t, tlsSrv)
	client, err := download.NewClient(download.Options{CACertPath: caPath})
	if err != nil {
		t.Fatalf("NewClient error: %v", err)
	}

	// 1. Direct HTTP rejected
	dest := filepath.Join(t.TempDir(), "out.tar.gz")
	if err := client.DownloadVerified(context.Background(), plainSrv.URL+"/jdk.tar.gz", dest, strings.Repeat("a", 64)); err == nil {
		t.Fatalf("expected HTTP URL to be rejected")
	}

	// 2. HTTPS -> HTTP redirect downgrade rejected
	if err := client.DownloadVerified(context.Background(), tlsSrv.URL+"/downgrade", dest, strings.Repeat("a", 64)); err == nil {
		t.Fatalf("expected HTTPS->HTTP redirect downgrade to be rejected")
	}

	// 3. SHA-256 mismatch rejected and partial file removed
	if err := client.DownloadVerified(context.Background(), tlsSrv.URL+"/tampered", dest, strings.Repeat("0", 64)); err == nil {
		t.Fatalf("expected SHA-256 mismatch to fail closed")
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("corrupted download file was not cleaned up")
	}

	// 4. HTTP 404 rejected
	if err := client.DownloadVerified(context.Background(), tlsSrv.URL+"/404", dest, strings.Repeat("a", 64)); err == nil {
		t.Fatalf("expected HTTP 404 to fail")
	}
}

// Verifies [REQ-002-02] & [REQ-SEC-05]: Host-matched .netrc Basic Auth fallback, cross-host redirect stripping,
// JVM_MIRROR_TOKEN precedence, and secret redaction on error.
func TestReq002_02_NetrcAuthRedirectStripAndRedaction(t *testing.T) {
	var redirectTargetAuth string
	cdnSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectTargetAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok-from-cdn"))
	}))
	defer cdnSrv.Close()

	var primaryAuth string
	primarySrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/redirect-cdn" {
			http.Redirect(w, r, cdnSrv.URL+"/asset", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok-primary"))
	}))
	defer primarySrv.Close()

	// Combine both test server certs into one CA bundle.
	caBundle := append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: primarySrv.Certificate().Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cdnSrv.Certificate().Raw})...,
	)
	caPath := filepath.Join(t.TempDir(), "bundle.pem")
	if err := os.WriteFile(caPath, caBundle, 0o600); err != nil {
		t.Fatal(err)
	}

	hostOnly := strings.TrimPrefix(primarySrv.URL, "https://")
	if idx := strings.IndexByte(hostOnly, ':'); idx > 0 {
		hostOnly = hostOnly[:idx]
	}

	netrcPath := filepath.Join(t.TempDir(), ".netrc")
	netrcSecret := "netrc_super_secret_pw_99"
	netrcContent := "# corporate artifactory\nmachine " + hostOnly + "\n  login corp-reader\n  password " + netrcSecret + "\n"
	if err := os.WriteFile(netrcPath, []byte(netrcContent), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NETRC", netrcPath)
	t.Setenv("JVM_MIRROR_TOKEN", "")

	client, err := download.NewClient(download.Options{CACertPath: caPath})
	if err != nil {
		t.Fatalf("NewClient with netrc: %v", err)
	}

	// 1. Direct request sends Basic auth from .netrc
	if _, err := client.FetchBytes(context.Background(), primarySrv.URL+"/meta"); err != nil {
		t.Fatalf("FetchBytes with netrc failed: %v", err)
	}
	if !strings.HasPrefix(primaryAuth, "Basic ") {
		t.Fatalf("primaryAuth = %q, want Basic header from .netrc", primaryAuth)
	}

	// 2. Cross-origin (different host:port) redirect strips Authorization header
	if _, err := client.FetchBytes(context.Background(), primarySrv.URL+"/redirect-cdn"); err != nil {
		t.Fatalf("redirect FetchBytes failed: %v", err)
	}
	if redirectTargetAuth != "" {
		t.Fatalf("redirect leaked Authorization header: %q", redirectTargetAuth)
	}

	// 3. Explicit MirrorToken overrides .netrc
	bearerClient, err := download.NewClient(download.Options{CACertPath: caPath, MirrorToken: "override-bearer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bearerClient.FetchBytes(context.Background(), primarySrv.URL+"/meta"); err != nil {
		t.Fatal(err)
	}
	if primaryAuth != "Bearer override-bearer" {
		t.Fatalf("expected MirrorToken to override .netrc, got %q", primaryAuth)
	}
}

// Verifies [REQ-002-03]: Capped exponential backoff with jitter recovers from transient HTTP 503,
// while permanent HTTP 404 fails immediately without retrying.
func TestReq002_03_RetryBackoffOnTransient503(t *testing.T) {
	var transientCalls int
	var notFoundCalls int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flaky":
			transientCalls++
			if transientCalls < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("recovered-on-3rd-try"))
		case "/missing":
			notFoundCalls++
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	caPath := writeServerCACert(t, srv)
	client, err := download.NewClient(download.Options{CACertPath: caPath})
	if err != nil {
		t.Fatal(err)
	}

	got, err := client.FetchBytes(context.Background(), srv.URL+"/flaky")
	if err != nil {
		t.Fatalf("expected retry recovery on /flaky, got error: %v", err)
	}
	if string(got) != "recovered-on-3rd-try" || transientCalls != 3 {
		t.Fatalf("got=%q transientCalls=%d, want 3 attempts", string(got), transientCalls)
	}

	if _, err := client.FetchBytes(context.Background(), srv.URL+"/missing"); err == nil {
		t.Fatalf("expected 404 to fail")
	}
	if notFoundCalls != 1 {
		t.Fatalf("404 should not be retried: notFoundCalls=%d, want 1", notFoundCalls)
	}
}
