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

const defaultZuluBaseURL = "https://api.azul.com"

func (r *Registry) fetchZulu(ctx context.Context, p platform.Info) ([]Release, error) {
	base := defaultZuluBaseURL
	if m := strings.TrimSpace(r.cfg.Mirrors["zulu"]); m != "" {
		base = strings.TrimRight(m, "/")
	}

	osParam := map[string]string{"darwin": "macos", "windows": "windows", "linux": "linux"}[p.OS]
	archParam := map[string]string{"arm64": "arm", "amd64": "x86"}[p.Arch]
	hwBit := "64"
	archiveType := "tar.gz"
	if p.OS == "windows" {
		archiveType = "zip"
	}

	endpoint := fmt.Sprintf(
		"%s/metadata/v1/zulu/packages/?arch=%s&hw_bitness=%s&archive_type=%s&java_package_type=jdk&javafx_bundled=false&latest=true&os=%s&release_status=ga&page_size=50",
		base, archParam, hwBit, archiveType, osParam,
	)

	body, err := r.dl.FetchBytes(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("zulu provider failed: %w", err)
	}

	type zuluPkg struct {
		JavaVersion []int  `json:"java_version"`
		DownloadURL string `json:"download_url"`
		SHA256Hash  string `json:"sha256_hash"`
		Name        string `json:"name"`
	}
	var items []zuluPkg
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("parse zulu metadata: %w", err)
	}

	var releases []Release
	for _, item := range items {
		if len(item.JavaVersion) == 0 || item.JavaVersion[0] <= 0 {
			continue
		}
		if !config.IsValidSHA256(item.SHA256Hash) {
			continue
		}
		if err := config.ValidateHTTPSURL(item.DownloadURL); err != nil {
			continue
		}
		format, err := archiveFormatFromName(item.Name)
		if err != nil {
			continue
		}
		parts := make([]string, len(item.JavaVersion))
		for i, n := range item.JavaVersion {
			parts[i] = strconv.Itoa(n)
		}
		releases = append(releases, Release{
			Vendor:  "zulu",
			Version: strings.Join(parts, "."),
			Major:   item.JavaVersion[0],
			OS:      p.OS,
			Arch:    p.Arch,
			URL:     item.DownloadURL,
			SHA256:  strings.ToLower(item.SHA256Hash),
			Format:  format,
		})
	}
	return releases, nil
}
