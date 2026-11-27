package vendor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/h-t-a/jvm/internal/config"
	"github.com/h-t-a/jvm/internal/download"
	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/spec"
)

// Release describes a single downloadable, SHA-256-verified JDK package.
type Release struct {
	Vendor  string `json:"vendor"`
	Version string `json:"version"`
	Major   int    `json:"major"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Format  string `json:"format"`
}

// ID returns the canonical managed folder name (<vendor>-<version>).
func (r Release) ID() string {
	return r.Vendor + "-" + r.Version
}

type cachedList struct {
	FetchedAt time.Time `json:"fetched_at"`
	Releases  []Release `json:"releases"`
}

// Registry resolves JDK releases across enterprise manifests and live open-source vendors.
type Registry struct {
	cfg      *config.Config
	dl       *download.Client
	cacheDir string
}

// NewRegistry builds a Registry backed by cfg, dl, and local metadata cacheDir.
func NewRegistry(cfg *config.Config, dl *download.Client, cacheDir string) *Registry {
	return &Registry{
		cfg:      cfg,
		dl:       dl,
		cacheDir: cacheDir,
	}
}

// ListRemote fetches available JDK releases for vendorFilter ("" for all vendors) and platform p.
func (r *Registry) ListRemote(ctx context.Context, vendorFilter string, p platform.Info, refresh bool) ([]Release, error) {
	vendorFilter = strings.ToLower(strings.TrimSpace(vendorFilter))
	if vendorFilter != "" && !config.IsKnownVendor(vendorFilter) {
		return nil, fmt.Errorf("unknown vendor %q (allowed: %s)", vendorFilter, strings.Join(config.KnownVendors, ", "))
	}

	manifestRels, err := r.loadManifestReleases(ctx, p, refresh)
	if err != nil {
		return nil, err
	}

	var result []Release
	for _, mr := range manifestRels {
		if vendorFilter == "" || mr.Vendor == vendorFilter {
			result = append(result, mr)
		}
	}

	if r.cfg.OfflineMirrorOnly {
		sortReleasesDesc(result)
		return result, nil
	}

	vendors := config.KnownVendors
	if vendorFilter != "" {
		vendors = []string{vendorFilter}
	}

	var firstErr error
	for _, v := range vendors {
		rels, err := r.listVendorCached(ctx, v, p, refresh)
		if err != nil {
			if vendorFilter != "" {
				return nil, err
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		result = append(result, rels...)
	}

	if len(result) == 0 && firstErr != nil {
		return nil, firstErr
	}
	sortReleasesDesc(result)
	return deduplicateReleases(result), nil
}

// Resolve selects the best matching release for specifier s on platform p.
func (r *Registry) Resolve(ctx context.Context, s spec.Spec, p platform.Info, refresh bool) (*Release, error) {
	rels, err := r.ListRemote(ctx, s.Vendor, p, refresh)
	if err != nil {
		return nil, err
	}

	var matched []Release
	for _, rel := range rels {
		if rel.Vendor != s.Vendor || rel.OS != p.OS || rel.Arch != p.Arch {
			continue
		}
		if s.IsExact {
			if rel.Version == s.Version || strings.HasPrefix(rel.Version, s.Version+"+") || strings.HasPrefix(rel.Version, s.Version+".") {
				matched = append(matched, rel)
			}
		} else if rel.Major == s.Major {
			matched = append(matched, rel)
		}
	}

	if len(matched) == 0 {
		if p.OS == "darwin" && p.Arch == "arm64" && s.Vendor == "temurin" && s.Major <= 8 {
			return nil, fmt.Errorf(
				"no native %s/%s build found for %s: Eclipse Adoptium Temurin %d does not publish native Apple Silicon builds; "+
					"try a native open-source arm64 build instead: `jvm install zulu@%d` or `jvm install corretto@%d`",
				p.OS, p.Arch, s.String(), s.Major, s.Major, s.Major,
			)
		}
		if p.OS == "darwin" && p.Arch == "arm64" {
			return nil, fmt.Errorf(
				"no native %s/%s release found for %s (if this vendor lacks an Apple Silicon build for JDK %d, try `jvm install zulu@%d` or `jvm install corretto@%d`)",
				p.OS, p.Arch, s.String(), s.Major, s.Major, s.Major,
			)
		}
		return nil, fmt.Errorf("no %s/%s release found matching %s", p.OS, p.Arch, s.String())
	}

	sortReleasesDesc(matched)
	best := matched[0]
	return &best, nil
}

func (r *Registry) listVendorCached(ctx context.Context, vendorName string, p platform.Info, refresh bool) ([]Release, error) {
	cachePath := filepath.Join(r.cacheDir, fmt.Sprintf("%s-%s-%s.json", vendorName, p.OS, p.Arch))
	ttl := time.Duration(r.cfg.CacheTTLSeconds) * time.Second

	if !refresh && ttl > 0 && r.cacheDir != "" {
		if rels, ok := readCache(cachePath, ttl); ok {
			return rels, nil
		}
	}

	var (
		rels []Release
		err  error
	)
	switch vendorName {
	case "temurin":
		rels, err = r.fetchTemurin(ctx, p)
	case "zulu":
		rels, err = r.fetchZulu(ctx, p)
	case "corretto":
		rels, err = r.fetchCorretto(ctx, p)
	case "graalvm":
		rels, err = r.fetchGraalVM(ctx, p)
	default:
		return nil, fmt.Errorf("unsupported vendor %q", vendorName)
	}
	if err != nil {
		return nil, err
	}

	if ttl > 0 && r.cacheDir != "" {
		_ = writeCache(cachePath, rels)
	}
	return rels, nil
}

func (r *Registry) loadManifestReleases(ctx context.Context, p platform.Info, refresh bool) ([]Release, error) {
	var all []Release
	for _, e := range r.cfg.Releases {
		if e.OS == p.OS && e.Arch == p.Arch {
			all = append(all, Release{
				Vendor:  strings.ToLower(e.Vendor),
				Version: e.Version,
				Major:   e.Major,
				OS:      e.OS,
				Arch:    e.Arch,
				URL:     e.URL,
				SHA256:  strings.ToLower(e.SHA256),
				Format:  e.Format,
			})
		}
	}

	if r.cfg.ManifestURL == "" {
		return all, nil
	}

	cachePath := filepath.Join(r.cacheDir, fmt.Sprintf("manifest-%s-%s.json", p.OS, p.Arch))
	ttl := time.Duration(r.cfg.CacheTTLSeconds) * time.Second
	if !refresh && ttl > 0 && r.cacheDir != "" {
		if cached, ok := readCache(cachePath, ttl); ok {
			return append(all, cached...), nil
		}
	}

	body, err := r.dl.FetchBytes(ctx, r.cfg.ManifestURL)
	if err != nil {
		return nil, fmt.Errorf("fetch enterprise manifest: %w", err)
	}
	var remoteCfg struct {
		Releases []config.ReleaseEntry `json:"releases"`
	}
	if err := json.Unmarshal(body, &remoteCfg); err != nil {
		return nil, fmt.Errorf("parse enterprise manifest: %w", err)
	}

	var fetched []Release
	for i, e := range remoteCfg.Releases {
		if err := config.ValidateHTTPSURL(e.URL); err != nil {
			return nil, fmt.Errorf("remote manifest releases[%d]: %w", i, err)
		}
		if !config.IsValidSHA256(e.SHA256) {
			return nil, fmt.Errorf("remote manifest releases[%d]: invalid sha256", i)
		}
		if e.OS == p.OS && e.Arch == p.Arch {
			fetched = append(fetched, Release{
				Vendor:  strings.ToLower(e.Vendor),
				Version: e.Version,
				Major:   e.Major,
				OS:      e.OS,
				Arch:    e.Arch,
				URL:     e.URL,
				SHA256:  strings.ToLower(e.SHA256),
				Format:  e.Format,
			})
		}
	}
	if ttl > 0 && r.cacheDir != "" {
		_ = writeCache(cachePath, fetched)
	}
	return append(all, fetched...), nil
}

func readCache(path string, ttl time.Duration) ([]Release, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var c cachedList
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, false
	}
	if time.Since(c.FetchedAt) > ttl {
		return nil, false
	}
	return c.Releases, true
}

func writeCache(path string, rels []Release) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(cachedList{
		FetchedAt: time.Now().UTC(),
		Releases:  rels,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, payload, 0o600)
}

func sortReleasesDesc(rels []Release) {
	sort.SliceStable(rels, func(i, j int) bool {
		if rels[i].Major != rels[j].Major {
			return rels[i].Major > rels[j].Major
		}
		if rels[i].Vendor != rels[j].Vendor {
			return rels[i].Vendor < rels[j].Vendor
		}
		return compareVersionStrings(rels[i].Version, rels[j].Version) > 0
	})
}

func deduplicateReleases(rels []Release) []Release {
	seen := make(map[string]struct{}, len(rels))
	out := make([]Release, 0, len(rels))
	for _, r := range rels {
		key := fmt.Sprintf("%s|%s|%s|%s", r.Vendor, r.Version, r.OS, r.Arch)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, r)
	}
	return out
}

func compareVersionStrings(a, b string) int {
	pa := splitNumericParts(a)
	pb := splitNumericParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return strings.Compare(a, b)
}

func splitNumericParts(v string) []int {
	parts := strings.FieldsFunc(v, func(r rune) bool {
		return r == '.' || r == '+' || r == '-' || r == '_' || r == 'u' || r == 'b'
	})
	nums := make([]int, 0, len(parts))
	for _, p := range parts {
		if n, err := strconv.Atoi(p); err == nil {
			nums = append(nums, n)
		}
	}
	return nums
}

func archiveFormatFromName(name string) (string, error) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "tar.gz", nil
	case strings.HasSuffix(lower, ".zip"):
		return "zip", nil
	default:
		return "", errors.New("unsupported archive suffix")
	}
}
