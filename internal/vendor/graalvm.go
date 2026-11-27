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

const defaultGraalVMBaseURL = "https://api.github.com"

func (r *Registry) fetchGraalVM(ctx context.Context, p platform.Info) ([]Release, error) {
	base := defaultGraalVMBaseURL
	if m := strings.TrimSpace(r.cfg.Mirrors["graalvm"]); m != "" {
		base = strings.TrimRight(m, "/")
	}

	endpoint := base + "/repos/graalvm/graalvm-ce-builds/releases?per_page=10"
	body, err := r.dl.FetchBytes(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("graalvm provider failed: %w", err)
	}

	type ghAsset struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}
	type ghRelease struct {
		TagName    string    `json:"tag_name"`
		Prerelease bool      `json:"prerelease"`
		Draft      bool      `json:"draft"`
		Assets     []ghAsset `json:"assets"`
	}

	var ghRels []ghRelease
	if err := json.Unmarshal(body, &ghRels); err != nil {
		return nil, fmt.Errorf("parse graalvm releases: %w", err)
	}

	osToken := map[string]string{"darwin": "macos", "windows": "windows", "linux": "linux"}[p.OS]
	archToken := map[string]string{"arm64": "aarch64", "amd64": "x64"}[p.Arch]
	extToken := ".tar.gz"
	if p.OS == "windows" {
		extToken = ".zip"
	}

	var releases []Release
	for _, gr := range ghRels {
		if gr.Draft || gr.Prerelease {
			continue
		}
		ver := strings.TrimPrefix(gr.TagName, "jdk-")
		parts := strings.Split(ver, ".")
		major, err := strconv.Atoi(parts[0])
		if err != nil || major <= 0 {
			continue
		}

		shaAssets := map[string]string{}
		for _, a := range gr.Assets {
			if strings.HasSuffix(a.Name, ".sha256") {
				shaAssets[strings.TrimSuffix(a.Name, ".sha256")] = a.BrowserDownloadURL
			}
		}

		needle := fmt.Sprintf("_%s-%s_bin%s", osToken, archToken, extToken)
		for _, a := range gr.Assets {
			if !strings.HasPrefix(a.Name, "graalvm-community-jdk-") || !strings.HasSuffix(a.Name, needle) {
				continue
			}
			shaURL, ok := shaAssets[a.Name]
			if !ok {
				continue
			}
			if err := config.ValidateHTTPSURL(a.BrowserDownloadURL); err != nil {
				continue
			}
			shaBody, err := r.dl.FetchBytes(ctx, shaURL)
			if err != nil {
				continue
			}
			shaField := strings.Fields(string(shaBody))
			if len(shaField) == 0 || !config.IsValidSHA256(shaField[0]) {
				continue
			}
			format, err := archiveFormatFromName(a.Name)
			if err != nil {
				continue
			}
			releases = append(releases, Release{
				Vendor:  "graalvm",
				Version: ver,
				Major:   major,
				OS:      p.OS,
				Arch:    p.Arch,
				URL:     a.BrowserDownloadURL,
				SHA256:  strings.ToLower(shaField[0]),
				Format:  format,
			})
		}
	}
	return releases, nil
}
