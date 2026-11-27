package download

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/h-t-a/jvm/internal/config"
)

const (
	maxMetadataBytes = 32 << 20 // 32 MiB
	maxRedirects     = 10
	userAgent        = "jvm-cli/0.1"
)

// Options configures the fail-closed HTTPS download client.
type Options struct {
	CACertPath  string
	MirrorToken string
	Timeout     time.Duration
}

// Client performs TLS 1.2+ verified HTTPS requests and SHA-256 checked file downloads.
type Client struct {
	httpClient  *http.Client
	mirrorToken string
}

// NewClient constructs a Client honoring system trust stores, optional corporate CA PEMs,
// standard HTTP(S) proxy env vars, TLS 1.2+ minimum, and HTTPS-only redirect checks.
func NewClient(opts Options) (*Client, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}

	caPath := strings.TrimSpace(opts.CACertPath)
	if caPath == "" {
		caPath = strings.TrimSpace(os.Getenv("JVM_CA_CERT"))
	}
	if caPath == "" {
		caPath = strings.TrimSpace(os.Getenv("SSL_CERT_FILE"))
	}
	if caPath != "" {
		pemBytes, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("read CA certificate %s: %w", caPath, err)
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("failed to parse PEM CA certificates from %s", caPath)
		}
	}

	token := strings.TrimSpace(opts.MirrorToken)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("JVM_MIRROR_TOKEN"))
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
		},
	}

	hc := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("stopped after too many redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, "https") {
				return fmt.Errorf("refused redirect downgrade to insecure scheme %q", req.URL.Scheme)
			}
			if req.URL.User != nil {
				return errors.New("refused redirect containing embedded credentials")
			}
			// Never leak bearer tokens across different redirect hosts.
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}

	return &Client{
		httpClient:  hc,
		mirrorToken: token,
	}, nil
}

// RedactSecret scrubs secret tokens from error or log messages.
func RedactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[REDACTED]")
}

func (c *Client) newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	if err := config.ValidateHTTPSURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if c.mirrorToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.mirrorToken)
	}
	return req, nil
}

// FetchBytes performs a bounded HTTPS GET request and returns the response bytes.
func (c *Client) FetchBytes(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := c.newRequest(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New(RedactSecret(fmt.Sprintf("GET %s failed: %v", sanitizeURL(rawURL), err), c.mirrorToken))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s returned HTTP %d", sanitizeURL(rawURL), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", sanitizeURL(rawURL), err)
	}
	return body, nil
}

// DownloadVerified streams an HTTPS resource to destPath while verifying its SHA-256 digest.
// On any error or digest mismatch, destPath is immediately removed.
func (c *Client) DownloadVerified(ctx context.Context, rawURL, destPath, expectedSHA256 string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !config.IsValidSHA256(expected) {
		return fmt.Errorf("mandatory 64-char hex SHA-256 checksum is missing or invalid")
	}
	req, err := c.newRequest(ctx, rawURL)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return errors.New(RedactSecret(fmt.Sprintf("download %s failed: %v", sanitizeURL(rawURL), err), c.mirrorToken))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s returned HTTP %d", sanitizeURL(rawURL), resp.StatusCode)
	}

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create temp file %s: %w", destPath, err)
	}

	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(destPath)
	}

	hasher := sha256.New()
	if _, err := io.Copy(f, io.TeeReader(resp.Body, hasher)); err != nil {
		cleanup()
		return fmt.Errorf("stream download from %s: %w", sanitizeURL(rawURL), err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(destPath)
		return fmt.Errorf("flush download %s: %w", destPath, err)
	}

	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != expected {
		_ = os.Remove(destPath)
		return fmt.Errorf("SHA-256 verification failed for %s: expected %s, got %s", sanitizeURL(rawURL), expected, actual)
	}
	return nil
}

func sanitizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	u.RawQuery = ""
	return u.String()
}
