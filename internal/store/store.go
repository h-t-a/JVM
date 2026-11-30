package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/spec"
)

// Kind identifies how a JDK installation is tracked.
type Kind string

const (
	KindManaged  Kind = "managed"
	KindImported Kind = "imported"
	KindSystem   Kind = "system"
)

var safeIDRe = regexp.MustCompile(`^[a-zA-Z0-9._+-]{1,96}$`)

// InstalledJDK describes an installed, imported, or OS-discovered JDK.
type InstalledJDK struct {
	ID       string `json:"id"`
	Vendor   string `json:"vendor"`
	Version  string `json:"version"`
	Major    int    `json:"major"`
	JavaHome string `json:"java_home"`
	RootDir  string `json:"root_dir"`
	Kind     Kind   `json:"kind"`
}

type managedMeta struct {
	ID          string `json:"id"`
	Vendor      string `json:"vendor"`
	Version     string `json:"version"`
	Major       int    `json:"major"`
	JavaHomeRel string `json:"java_home_rel"`
}

// Store manages the ~/.jvm directory layout, installed versions, locks, imports, and current link.
type Store struct {
	Home string
}

// New creates a Store rooted at home (e.g. ~/.jvm).
func New(home string) *Store {
	return &Store{Home: filepath.Clean(home)}
}

func (s *Store) VersionsDir() string { return filepath.Join(s.Home, "versions") }
func (s *Store) CurrentLink() string { return filepath.Join(s.Home, "current") }
func (s *Store) BinDir() string      { return filepath.Join(s.Home, "bin") }
func (s *Store) CacheDir() string    { return filepath.Join(s.Home, "cache") }
func (s *Store) LocksDir() string    { return filepath.Join(s.Home, "locks") }
func (s *Store) TmpDir() string      { return filepath.Join(s.Home, "tmp") }
func (s *Store) ImportsFile() string { return filepath.Join(s.Home, "imports.json") }

// EnsureLayout creates all required subdirectories under ~/.jvm.
func (s *Store) EnsureLayout() error {
	for _, dir := range []string{
		s.Home,
		s.VersionsDir(),
		s.BinDir(),
		s.CacheDir(),
		s.LocksDir(),
		s.TmpDir(),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	return nil
}

func validateID(id string) error {
	if !safeIDRe.MatchString(id) || strings.Contains(id, "..") || strings.HasPrefix(id, ".") || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid JDK identifier %q", id)
	}
	return nil
}

// InstallFromDir atomically moves an extracted JDK directory into ~/.jvm/versions/<id>.
func (s *Store) InstallFromDir(id, vendorName, version string, major int, extractedRoot string) (*InstalledJDK, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	if err := s.EnsureLayout(); err != nil {
		return nil, err
	}

	targetRoot := filepath.Join(s.VersionsDir(), id)
	if info, err := os.Stat(targetRoot); err == nil && info.IsDir() {
		javaHome, err := platform.ResolveJavaHome(targetRoot)
		if err == nil {
			return &InstalledJDK{
				ID:       id,
				Vendor:   vendorName,
				Version:  version,
				Major:    major,
				JavaHome: javaHome,
				RootDir:  targetRoot,
				Kind:     KindManaged,
			}, nil
		}
	}

	// Unwrap single top-level directory common in JDK tarballs/zips (e.g., jdk-21.0.10+7/).
	srcDir := extractedRoot
	if _, directErr := platform.ResolveJavaHome(filepath.Join(extractedRoot, "Contents", "Home")); directErr != nil {
		entries, err := os.ReadDir(extractedRoot)
		if err != nil {
			return nil, fmt.Errorf("inspect extracted dir: %w", err)
		}
		var subDirs []string
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				subDirs = append(subDirs, filepath.Join(extractedRoot, e.Name()))
			}
		}
		if len(subDirs) == 1 {
			srcDir = subDirs[0]
		}
	}

	resolvedSrcHome, err := platform.ResolveJavaHome(srcDir)
	if err != nil {
		return nil, fmt.Errorf("extracted archive is not a valid JDK: %w", err)
	}
	relHome, err := filepath.Rel(srcDir, resolvedSrcHome)
	if err != nil {
		return nil, err
	}

	if err := os.Rename(srcDir, targetRoot); err != nil {
		return nil, fmt.Errorf("atomic install to %s failed: %w", targetRoot, err)
	}

	meta := managedMeta{
		ID:          id,
		Vendor:      strings.ToLower(vendorName),
		Version:     version,
		Major:       major,
		JavaHomeRel: filepath.ToSlash(relHome),
	}
	if metaBytes, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(targetRoot, ".jvm-meta.json"), metaBytes, 0o600)
	}

	finalJavaHome := filepath.Clean(filepath.Join(targetRoot, relHome))
	return &InstalledJDK{
		ID:       id,
		Vendor:   meta.Vendor,
		Version:  version,
		Major:    major,
		JavaHome: finalJavaHome,
		RootDir:  targetRoot,
		Kind:     KindManaged,
	}, nil
}

// ListManaged enumerates all JDKs installed inside ~/.jvm/versions/.
func (s *Store) ListManaged() ([]InstalledJDK, error) {
	entries, err := os.ReadDir(s.VersionsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var out []InstalledJDK
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		root := filepath.Join(s.VersionsDir(), e.Name())
		jdk, err := readManagedJDK(e.Name(), root)
		if err != nil {
			continue
		}
		out = append(out, *jdk)
	}
	sortInstalled(out)
	return out, nil
}

func readManagedJDK(id, root string) (*InstalledJDK, error) {
	metaPath := filepath.Join(root, ".jvm-meta.json")
	if data, err := os.ReadFile(metaPath); err == nil {
		var m managedMeta
		if json.Unmarshal(data, &m) == nil && m.Vendor != "" && m.Version != "" {
			javaHome := filepath.Clean(filepath.Join(root, filepath.FromSlash(m.JavaHomeRel)))
			if _, err := platform.ResolveJavaHome(javaHome); err == nil {
				return &InstalledJDK{
					ID:       id,
					Vendor:   m.Vendor,
					Version:  m.Version,
					Major:    m.Major,
					JavaHome: javaHome,
					RootDir:  root,
					Kind:     KindManaged,
				}, nil
			}
		}
	}

	javaHome, err := platform.ResolveJavaHome(root)
	if err != nil {
		return nil, err
	}
	vendorName, ver, major := InspectReleaseFile(javaHome, id)
	return &InstalledJDK{
		ID:       id,
		Vendor:   vendorName,
		Version:  ver,
		Major:    major,
		JavaHome: javaHome,
		RootDir:  root,
		Kind:     KindManaged,
	}, nil
}

// ListImports loads externally registered JDK paths from ~/.jvm/imports.json.
func (s *Store) ListImports() ([]InstalledJDK, error) {
	data, err := os.ReadFile(s.ImportsFile())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var items []InstalledJDK
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.ImportsFile(), err)
	}
	sortInstalled(items)
	return items, nil
}

// Import validates and registers an external JDK directory without copying any files.
func (s *Store) Import(alias, rawPath string) (*InstalledJDK, error) {
	if err := s.EnsureLayout(); err != nil {
		return nil, err
	}
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		return nil, fmt.Errorf("resolve path %q: %w", rawPath, err)
	}
	javaHome, err := platform.ResolveJavaHome(absPath)
	if err != nil {
		return nil, fmt.Errorf("path %q is not a valid JDK: %w", absPath, err)
	}
	vendorName, ver, major := InspectReleaseFile(javaHome, filepath.Base(absPath))

	id := alias
	if strings.TrimSpace(id) == "" {
		id = fmt.Sprintf("imported-%s-%s", vendorName, ver)
	}
	if err := validateID(id); err != nil {
		return nil, err
	}

	items, err := s.ListImports()
	if err != nil {
		return nil, err
	}
	entry := InstalledJDK{
		ID:       id,
		Vendor:   vendorName,
		Version:  ver,
		Major:    major,
		JavaHome: javaHome,
		RootDir:  absPath,
		Kind:     KindImported,
	}

	replaced := false
	for i := range items {
		if items[i].ID == id || filepath.Clean(items[i].JavaHome) == filepath.Clean(javaHome) {
			items[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		items = append(items, entry)
	}

	payload, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.ImportsFile(), payload, 0o600); err != nil {
		return nil, err
	}
	return &entry, nil
}

// SetDefault atomically updates ~/.jvm/current to target javaHome (symlink on Unix, NTFS junction on Windows).
func (s *Store) SetDefault(javaHome string) error {
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	absTarget, err := filepath.Abs(javaHome)
	if err != nil {
		return err
	}
	if _, err := platform.ResolveJavaHome(absTarget); err != nil {
		return fmt.Errorf("cannot set default to invalid JDK %s: %w", absTarget, err)
	}
	return setLink(s.CurrentLink(), absTarget)
}

// ReadDefault returns the target path of ~/.jvm/current, or "" if no default is configured.
func (s *Store) ReadDefault() (string, error) {
	target, err := readLink(s.CurrentLink())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return target, nil
}

// Uninstall removes a managed JDK strictly inside ~/.jvm/versions/<id>.
// External imported or system JDKs are never deleted.
func (s *Store) Uninstall(id string) error {
	if err := validateID(id); err != nil {
		return err
	}

	// Explicitly refuse imported entries by ID.
	if imports, err := s.ListImports(); err == nil {
		for _, imp := range imports {
			if imp.ID == id {
				return fmt.Errorf("refusing to uninstall external imported JDK %q (only managed JDKs under %s can be uninstalled)", id, s.VersionsDir())
			}
		}
	}

	absVersions, err := filepath.Abs(s.VersionsDir())
	if err != nil {
		return err
	}
	target := filepath.Join(absVersions, id)
	rel, err := filepath.Rel(absVersions, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.Contains(rel, string(filepath.Separator)) {
		return fmt.Errorf("refusing to uninstall path outside managed store: %q", id)
	}

	info, err := os.Lstat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("managed JDK %q is not installed", id)
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("managed JDK %q is not a directory", id)
	}

	// If current link targets this JDK, clear it safely before removal.
	if cur, err := s.ReadDefault(); err == nil && cur != "" {
		if curRel, relErr := filepath.Rel(target, cur); relErr == nil && curRel != ".." && !strings.HasPrefix(curRel, ".."+string(filepath.Separator)) {
			_ = removeLink(s.CurrentLink())
		}
	}

	return os.RemoveAll(target)
}

// FindMatching locates the best installed JDK matching sp across managed, imported, and optional system JDKs.
func (s *Store) FindMatching(sp spec.Spec, systemJDKs []InstalledJDK) (*InstalledJDK, error) {
	managed, err := s.ListManaged()
	if err != nil {
		return nil, err
	}
	imported, err := s.ListImports()
	if err != nil {
		return nil, err
	}

	// Priority order: managed -> imported -> system.
	groups := [][]InstalledJDK{managed, imported, systemJDKs}
	for _, group := range groups {
		if found := matchInGroup(sp, group); found != nil {
			return found, nil
		}
	}
	return nil, nil
}

func matchInGroup(sp spec.Spec, items []InstalledJDK) *InstalledJDK {
	var candidates []InstalledJDK
	for _, item := range items {
		if item.ID == sp.Raw {
			c := item
			return &c
		}
		if item.Vendor != sp.Vendor {
			continue
		}
		if sp.IsExact {
			if item.Version == sp.Version || strings.HasPrefix(item.Version, sp.Version+"+") || strings.HasPrefix(item.Version, sp.Version+".") {
				candidates = append(candidates, item)
			}
		} else if item.Major == sp.Major {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sortInstalled(candidates)
	best := candidates[0]
	return &best
}

// InspectReleaseFile parses $JAVA_HOME/release for IMPLEMENTOR and JAVA_VERSION, falling back to dirName.
func InspectReleaseFile(javaHome, fallbackName string) (vendorName, version string, major int) {
	vendorName = "system"
	version = fallbackName

	f, err := os.Open(filepath.Join(javaHome, "release"))
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			v = strings.Trim(v, `"' `)
			switch k {
			case "JAVA_VERSION":
				if v != "" {
					version = v
				}
			case "IMPLEMENTOR":
				vendorName = classifyImplementor(v)
			}
		}
	}

	if vendorName == "system" {
		vendorName = classifyImplementor(fallbackName)
	}
	major = parseMajor(version)
	if major == 0 {
		major = parseMajor(fallbackName)
	}
	return vendorName, version, major
}

func classifyImplementor(s string) string {
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "adoptium"), strings.Contains(lower, "temurin"), strings.Contains(lower, "adoptopenjdk"):
		return "temurin"
	case strings.Contains(lower, "azul"), strings.Contains(lower, "zulu"):
		return "zulu"
	case strings.Contains(lower, "amazon"), strings.Contains(lower, "corretto"):
		return "corretto"
	case strings.Contains(lower, "graal"):
		return "graalvm"
	default:
		return "system"
	}
}

var majorDigitsRe = regexp.MustCompile(`[0-9]+`)

func parseMajor(ver string) int {
	clean := strings.TrimSpace(ver)
	if strings.HasPrefix(clean, "1.") {
		rest := strings.TrimPrefix(clean, "1.")
		if m := majorDigitsRe.FindString(rest); m != "" {
			if n, err := strconv.Atoi(m); err == nil {
				return n
			}
		}
	}
	if m := majorDigitsRe.FindString(clean); m != "" {
		if n, err := strconv.Atoi(m); err == nil {
			return n
		}
	}
	return 0
}

func sortInstalled(items []InstalledJDK) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Major != items[j].Major {
			return items[i].Major > items[j].Major
		}
		if items[i].Vendor != items[j].Vendor {
			return items[i].Vendor < items[j].Vendor
		}
		return items[i].Version > items[j].Version
	})
}
