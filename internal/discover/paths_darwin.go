//go:build darwin

package discover

import (
	"os"
	"path/filepath"
)

func defaultSystemPaths() []string {
	paths := []string{"/Library/Java/JavaVirtualMachines"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, "Library", "Java", "JavaVirtualMachines"))
	}
	return paths
}
