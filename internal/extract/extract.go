package extract

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxSingleFileBytes int64 = 2 << 30 // 2 GiB
	maxTotalBytes      int64 = 4 << 30 // 4 GiB
)

// Extract unpacks a verified .tar.gz or .zip archive into destDir with strict path containment.
func Extract(archivePath, format, destDir string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "tar.gz", "tgz":
		return ExtractTarGz(archivePath, destDir)
	case "zip":
		return ExtractZip(archivePath, destDir)
	default:
		return fmt.Errorf("unsupported archive format %q", format)
	}
}

func safeJoin(absDest, entryName string) (string, error) {
	if entryName == "" || strings.ContainsRune(entryName, '\x00') {
		return "", fmt.Errorf("invalid archive entry name %q", entryName)
	}
	if strings.HasPrefix(entryName, "/") || strings.HasPrefix(entryName, `\`) {
		return "", fmt.Errorf("archive entry %q uses absolute path", entryName)
	}
	// Reject Windows drive-letter prefixes (e.g. C:\...) on all platforms.
	if len(entryName) >= 2 && entryName[1] == ':' {
		return "", fmt.Errorf("archive entry %q contains drive prefix", entryName)
	}

	normalized := strings.ReplaceAll(entryName, `\`, "/")
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", fmt.Errorf("archive entry %q attempts directory traversal", entryName)
		}
	}

	target := filepath.Join(absDest, filepath.FromSlash(normalized))
	rel, err := filepath.Rel(absDest, target)
	if err != nil {
		return "", fmt.Errorf("resolve relative path for %q: %w", entryName, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("archive entry %q escapes destination root", entryName)
	}
	return target, nil
}

func validateSymlinkTarget(absDest, linkPath, linkTarget string) error {
	if linkTarget == "" || strings.ContainsRune(linkTarget, '\x00') {
		return errors.New("empty or null symlink target")
	}
	if filepath.IsAbs(linkTarget) || strings.HasPrefix(linkTarget, "/") || strings.HasPrefix(linkTarget, `\`) {
		return fmt.Errorf("symlink %q points to absolute path %q", linkPath, linkTarget)
	}
	if len(linkTarget) >= 2 && linkTarget[1] == ':' {
		return fmt.Errorf("symlink %q contains drive prefix %q", linkPath, linkTarget)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), filepath.FromSlash(strings.ReplaceAll(linkTarget, `\`, "/"))))
	rel, err := filepath.Rel(absDest, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("symlink %q -> %q escapes destination root", linkPath, linkTarget)
	}
	return nil
}

// ExtractTarGz safely unpacks a gzipped tar archive into destDir.
func ExtractTarGz(archivePath, destDir string) error {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	var totalWritten int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar header: %w", err)
		}

		// Skip PAX global/extended metadata headers.
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}

		target, err := safeJoin(absDest, hdr.Name)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxSingleFileBytes {
				return fmt.Errorf("tar entry %q exceeds size limit", hdr.Name)
			}
			totalWritten += hdr.Size
			if totalWritten > maxTotalBytes {
				return errors.New("tar archive exceeds maximum extracted size limit")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, hdr.Size+1)); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := validateSymlinkTarget(absDest, target, hdr.Linkname); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkDest, err := safeJoin(absDest, hdr.Linkname)
			if err != nil {
				return fmt.Errorf("unsafe hardlink %q -> %q: %w", hdr.Name, hdr.Linkname, err)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Link(linkDest, target); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported tar entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
	}
	return nil
}

// ExtractZip safely unpacks a zip archive into destDir.
func ExtractZip(archivePath, destDir string) error {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return err
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip archive: %w", err)
	}
	defer zr.Close()

	var totalWritten int64
	for _, zf := range zr.File {
		target, err := safeJoin(absDest, zf.Name)
		if err != nil {
			return err
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}

		// Handle symlink entries safely.
		if zf.Mode()&os.ModeSymlink != 0 {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			linkBytes, err := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if err != nil {
				return err
			}
			linkTarget := string(linkBytes)
			if err := validateSymlinkTarget(absDest, target, linkTarget); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(linkTarget, target); err != nil {
				return err
			}
			continue
		}

		if int64(zf.UncompressedSize64) > maxSingleFileBytes {
			return fmt.Errorf("zip entry %q exceeds size limit", zf.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}

		rc, err := zf.Open()
		if err != nil {
			return err
		}
		mode := zf.Mode() & 0o777
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		written, err := io.Copy(out, io.LimitReader(rc, maxSingleFileBytes+1))
		_ = rc.Close()
		if err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if written > maxSingleFileBytes {
			return fmt.Errorf("zip entry %q exceeded decompressed limit", zf.Name)
		}
		totalWritten += written
		if totalWritten > maxTotalBytes {
			return errors.New("zip archive exceeds maximum extracted size limit")
		}
	}
	return nil
}
