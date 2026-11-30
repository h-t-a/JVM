package vendor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/platform"
)

const defaultTemurinBaseURL = "https://api.adoptium.net"

var temurinFeatureVersions = []int{8, 11, 17, 21, 25}

func (r *Registry) fetchTemurin(ctx context.Context, p platform.Info) ([]Release, error) {
	base := defaultTemurinBaseURL
	if m := strings.TrimSpace(r.cfg.Mirrors["temurin"]); m != "" {
		base = strings.TrimRight(m, "/")
	}

	osParam := map[string]string{"darwin": "mac", "windows": "windows", "linux": "linux"}[p.OS]
	archParam := map[string]string{"arm64": "aarch64", "amd64": "x64"}[p.Arch]

	type adoptiumPkg struct {
		Link     string `json:"link"`
		Checksum string `json:"checksum"`
		Name     string `json:"name"`
	}
	type adoptiumBinary struct {
		OS           string      `json:"os"`
		Architecture string      `json:"architecture"`
		ImageType    string      `json:"image_type"`
		Package      adoptiumPkg `json:"package"`
	}
	type adoptiumRelease struct {
		VersionData struct {
			Major  int    `json:"major"`
			Semver string `json:"semver"`
		} `json:"version_data"`
		Binaries []adoptiumBinary `json:"binaries"`
	}

	var releases []Release
	var lastErr error
	for _, major := range temurinFeatureVersions {
		endpoint := fmt.Sprintf(
			"%s/v3/assets/feature_releases/%d/ga?architecture=%s&heap_size=normal&image_type=jdk&jvm_impl=hotspot&os=%s&page_size=5&vendor=eclipse",
			base, major, archParam, osParam,
		)
		body, err := r.dl.FetchBytes(ctx, endpoint)
		if err != nil {
			lastErr = err
			continue
		}
		var items []adoptiumRelease
		if err := json.Unmarshal(body, &items); err != nil {
			lastErr = fmt.Errorf("parse temurin response for JDK %d: %w", major, err)
			continue
		}
		for _, item := range items {
			for _, b := range item.Binaries {
				if b.ImageType != "jdk" || !config.IsValidSHA256(b.Package.Checksum) {
					continue
				}
				if err := config.ValidateHTTPSURL(b.Package.Link); err != nil {
					continue
				}
				format, err := archiveFormatFromName(b.Package.Name)
				if err != nil {
					continue
				}
				ver := strings.TrimSpace(item.VersionData.Semver)
				if ver == "" {
					continue
				}
				relMajor := item.VersionData.Major
				if relMajor <= 0 {
					relMajor = major
				}
				releases = append(releases, Release{
					Vendor:  "temurin",
					Version: ver,
					Major:   relMajor,
					OS:      p.OS,
					Arch:    p.Arch,
					URL:     b.Package.Link,
					SHA256:  strings.ToLower(b.Package.Checksum),
					Format:  format,
				})
			}
		}
	}

	if len(releases) == 0 && lastErr != nil {
		return nil, fmt.Errorf("temurin provider failed: %w", lastErr)
	}
	return releases, nil
}
