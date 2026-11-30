//go:build !windows

package store

import (
	"fmt"
	"os"
	"path/filepath"
)

func setLink(linkPath, targetPath string) error {
	tmpLink := filepath.Join(filepath.Dir(linkPath), fmt.Sprintf(".current.tmp.%d", os.Getpid()))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(targetPath, tmpLink); err != nil {
		return fmt.Errorf("create symlink %s -> %s: %w", tmpLink, targetPath, err)
	}
	if err := os.Rename(tmpLink, linkPath); err != nil {
		_ = os.Remove(tmpLink)
		return fmt.Errorf("swap symlink %s: %w", linkPath, err)
	}
	return nil
}

func readLink(linkPath string) (string, error) {
	return os.Readlink(linkPath)
}

func removeLink(linkPath string) error {
	return os.Remove(linkPath)
}
