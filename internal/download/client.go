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
	"math/rand/v2"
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
	maxRetryAttempts = 3
	retryBaseDelay   = 150 * time.Millisecond
	retryMaxDelay    = 1500 * time.Millisecond
	userAgent        = "jvm-cli/0.1"
)

// Options configures the fail-closed HTTPS download client.
type Options struct {
	CACertPath  string
	MirrorToken string
	NetrcPath   string
	Timeout     time.Duration
}

// Client performs TLS 1.2+ verified HTTPS requests and SHA-256 checked file downloads.
type Client struct {
	httpClient  *http.Client
	mirrorToken string
	netrc       *Netrc
}

// NewClient constructs a Client honoring system trust stores, optional corporate CA PEMs,
// standard HTTP(S) proxy env vars, bounded keep-alive pools, TLS 1.2+ minimum,
// .netrc fallback auth, and HTTPS-only redirect checks.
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

	netrcPath := strings.TrimSpace(opts.NetrcPath)
	if netrcPath == "" {
		netrcPath = ResolveNetrcPath()
	}
	// If $NETRC was explicitly set by user, surface parse/read errors; otherwise ignore missing default ~/.netrc.
	netrcStore, netrcErr := LoadNetrc(netrcPath)
	if netrcErr != nil && os.Getenv("NETRC") != "" {
		return nil, netrcErr
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}

	// Bounded connection pool parameters per /pb-net-design (client idle 60s < typical upstream 65-90s LB idle).
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		MaxConnsPerHost:       16,
		IdleConnTimeout:       60 * time.Second,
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
			// Never leak bearer or .netrc credentials across different redirect origins.
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}

	return &Client{
		httpClient:  hc,
		mirrorToken: token,
		netrc:       netrcStore,
	}, nil
}

// HasNetrc reports whether host credentials were loaded from .netrc / _netrc.
func (c *Client) HasNetrc() bool {
	return c != nil && c.netrc != nil
}

// RedactSecret scrubs secret tokens from error or log messages.
func RedactSecret(msg, secret string) string {
	if secret == "" {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "[REDACTED]")
}

func (c *Client) redactAll(msg string) string {
	out := RedactSecret(msg, c.mirrorToken)
	for _, s := range c.netrc.Secrets() {
		out = RedactSecret(out, s)
	}
	return out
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
	} else if login, pw, ok := c.netrc.Lookup(req.URL.Hostname()); ok {
		req.SetBasicAuth(login, pw)
	}
	return req, nil
}

func isTransientStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func sleepJitter(ctx context.Context, attempt int) error {
	ceiling := retryBaseDelay << attempt
	if ceiling > retryMaxDelay {
		ceiling = retryMaxDelay
	}
	wait := time.Duration(rand.Int64N(int64(ceiling) + 1))
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// FetchBytes performs a bounded HTTPS GET request with transient retry backoff and returns the response bytes.
func (c *Client) FetchBytes(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < maxRetryAttempts; attempt++ {
		req, err := c.newRequest(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, errors.New(c.redactAll(fmt.Sprintf("GET %s failed: %v", sanitizeURL(rawURL), err)))
		}

		if isTransientStatus(resp.StatusCode) && attempt+1 < maxRetryAttempts {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("GET %s returned HTTP %d", sanitizeURL(rawURL), resp.StatusCode)
			if err := sleepJitter(ctx, attempt); err != nil {
				return nil, err
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			code := resp.StatusCode
			_ = resp.Body.Close()
			return nil, fmt.Errorf("GET %s returned HTTP %d", sanitizeURL(rawURL), code)
		}

		body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataBytes))
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read response from %s: %w", sanitizeURL(rawURL), err)
		}
		return body, nil
	}
	return nil, lastErr
}

// DownloadVerified streams an HTTPS resource to destPath while verifying its SHA-256 digest.
// Transient 429/502/503/504 statuses are retried with full-jitter exponential backoff;
// on any final error or digest mismatch, destPath is immediately removed.
func (c *Client) DownloadVerified(ctx context.Context, rawURL, destPath, expectedSHA256 string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if !config.IsValidSHA256(expected) {
		return fmt.Errorf("mandatory 64-char hex SHA-256 checksum is missing or invalid")
	}

	var lastErr error
	for attempt := 0; attempt < maxRetryAttempts; attempt++ {
		req, err := c.newRequest(ctx, rawURL)
		if err != nil {
			return err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return errors.New(c.redactAll(fmt.Sprintf("download %s failed: %v", sanitizeURL(rawURL), err)))
		}

		if isTransientStatus(resp.StatusCode) && attempt+1 < maxRetryAttempts {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("download %s returned HTTP %d", sanitizeURL(rawURL), resp.StatusCode)
			if err := sleepJitter(ctx, attempt); err != nil {
				return err
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			code := resp.StatusCode
			_ = resp.Body.Close()
			return fmt.Errorf("download %s returned HTTP %d", sanitizeURL(rawURL), code)
		}

		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = resp.Body.Close()
			return fmt.Errorf("create temp file %s: %w", destPath, err)
		}

		hasher := sha256.New()
		_, copyErr := io.Copy(f, io.TeeReader(resp.Body, hasher))
		_ = resp.Body.Close()
		closeErr := f.Close()
		if copyErr != nil {
			_ = os.Remove(destPath)
			return fmt.Errorf("stream download from %s: %w", sanitizeURL(rawURL), copyErr)
		}
		if closeErr != nil {
			_ = os.Remove(destPath)
			return fmt.Errorf("flush download %s: %w", destPath, closeErr)
		}

		actual := hex.EncodeToString(hasher.Sum(nil))
		if actual != expected {
			_ = os.Remove(destPath)
			return fmt.Errorf("SHA-256 verification failed for %s: expected %s, got %s", sanitizeURL(rawURL), expected, actual)
		}
		return nil
	}
	return lastErr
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
