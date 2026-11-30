package vendor

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/platform"
)

const (
	defaultCorrettoBaseURL     = "https://corretto.github.io"
	defaultCorrettoDownloadURL = "https://corretto.aws"
)

func (r *Registry) fetchCorretto(ctx context.Context, p platform.Info) ([]Release, error) {
	base := defaultCorrettoBaseURL
	dlBase := defaultCorrettoDownloadURL
	if m := strings.TrimSpace(r.cfg.Mirrors["corretto"]); m != "" {
		base = strings.TrimRight(m, "/")
		dlBase = base
	}

	endpoint := base + "/corretto-downloads/latest_links/indexmap_with_checksum.json"
	body, err := r.dl.FetchBytes(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("corretto provider failed: %w", err)
	}

	// Corretto index schema: os -> arch -> imageType -> majorStr -> format -> {resource, checksum_sha256}
	type entry struct {
		Resource       string `json:"resource"`
		ChecksumSHA256 string `json:"checksum_sha256"`
	}
	var index map[string]map[string]map[string]map[string]map[string]entry
	if err := json.Unmarshal(body, &index); err != nil {
		return nil, fmt.Errorf("parse corretto index: %w", err)
	}

	osKey := map[string]string{"darwin": "macos", "windows": "windows", "linux": "linux"}[p.OS]
	archKey := map[string]string{"arm64": "aarch64", "amd64": "x64"}[p.Arch]
	fmtKey := "tar.gz"
	if p.OS == "windows" {
		fmtKey = "zip"
	}

	majors := index[osKey][archKey]["jdk"]
	var releases []Release
	for majorStr, formats := range majors {
		major, err := strconv.Atoi(majorStr)
		if err != nil || major <= 0 {
			continue
		}
		item, ok := formats[fmtKey]
		if !ok || !config.IsValidSHA256(item.ChecksumSHA256) || item.Resource == "" {
			continue
		}
		fullURL := item.Resource
		if strings.HasPrefix(fullURL, "/") {
			fullURL = dlBase + fullURL
		}
		if err := config.ValidateHTTPSURL(fullURL); err != nil {
			continue
		}
		ver := extractCorrettoVersion(item.Resource, majorStr)
		releases = append(releases, Release{
			Vendor:  "corretto",
			Version: ver,
			Major:   major,
			OS:      p.OS,
			Arch:    p.Arch,
			URL:     fullURL,
			SHA256:  strings.ToLower(item.ChecksumSHA256),
			Format:  fmtKey,
		})
	}
	return releases, nil
}

func extractCorrettoVersion(resource, fallbackMajor string) string {
	// e.g. /downloads/resources/21.0.5.11.1/amazon-corretto-21.0.5.11.1-macosx-aarch64.tar.gz
	parts := strings.Split(strings.Trim(resource, "/"), "/")
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "resources" && i+1 < len(parts) && parts[i+1] != "" {
			return parts[i+1]
		}
	}
	return fallbackMajor
}
