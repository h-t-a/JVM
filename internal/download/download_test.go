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
