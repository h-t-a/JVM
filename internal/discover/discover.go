package discover

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/h-t-a/jvm/internal/platform"
	"github.com/h-t-a/jvm/internal/store"
)

// ScanSystem discovers pre-installed OS JDKs in standard platform directories (read-only).
func ScanSystem() []store.InstalledJDK {
	return ScanPaths(defaultSystemPaths())
}

// ScanPaths inspects shallow child directories of each baseDir for valid JDK installations.
func ScanPaths(baseDirs []string) []store.InstalledJDK {
	seen := map[string]struct{}{}
	var out []store.InstalledJDK

	for _, base := range baseDirs {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			root := filepath.Join(base, e.Name())
			javaHome, err := platform.ResolveJavaHome(root)
			if err != nil {
				continue
			}
			cleanHome := filepath.Clean(javaHome)
			if _, ok := seen[cleanHome]; ok {
				continue
			}
			seen[cleanHome] = struct{}{}

			vendorName, ver, major := store.InspectReleaseFile(cleanHome, e.Name())
			out = append(out, store.InstalledJDK{
				ID:       fmt.Sprintf("system-%s-%s", vendorName, ver),
				Vendor:   vendorName,
				Version:  ver,
				Major:    major,
				JavaHome: cleanHome,
				RootDir:  root,
				Kind:     store.KindSystem,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Major != out[j].Major {
			return out[i].Major > out[j].Major
		}
		if out[i].Vendor != out[j].Vendor {
			return out[i].Vendor < out[j].Vendor
		}
		return out[i].Version > out[j].Version
	})
	return out
}
