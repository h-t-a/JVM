//go:build windows

package store

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const (
	ioReparseTagMountPoint = 0xA0000003
	fsctlSetReparsePoint   = 0x000900A4
)

// setLink creates or atomically replaces a Windows NTFS directory junction.
// NTFS junctions work for standard unprivileged users without Administrator rights or Developer Mode.
func setLink(linkPath, targetPath string) error {
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return err
	}
	absTarget = strings.TrimRight(absTarget, `\`)

	// Remove existing junction reparse point only (os.Remove never deletes target directory contents).
	if _, err := os.Lstat(linkPath); err == nil {
		if err := os.Remove(linkPath); err != nil {
			return fmt.Errorf("remove previous junction %s: %w", linkPath, err)
		}
	}

	if err := os.Mkdir(linkPath, 0o755); err != nil {
		return fmt.Errorf("create junction mount directory %s: %w", linkPath, err)
	}

	cleanupDir := true
	defer func() {
		if cleanupDir {
			_ = os.Remove(linkPath)
		}
	}()

	ptr, err := windows.UTF16PtrFromString(linkPath)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(
		ptr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return fmt.Errorf("open junction handle %s: %w", linkPath, err)
	}
	defer windows.CloseHandle(handle)

	buf := buildMountPointReparseBuffer(`\??\`+absTarget, absTarget)
	var bytesReturned uint32
	if err := windows.DeviceIoControl(
		handle,
		fsctlSetReparsePoint,
		&buf[0],
		uint32(len(buf)),
		nil,
		0,
		&bytesReturned,
		nil,
	); err != nil {
		return fmt.Errorf("FSCTL_SET_REPARSE_POINT %s -> %s: %w", linkPath, absTarget, err)
	}

	cleanupDir = false
	return nil
}

func buildMountPointReparseBuffer(substituteName, printName string) []byte {
	subUTF16 := utf16.Encode([]rune(substituteName))
	printUTF16 := utf16.Encode([]rune(printName))

	subByteLen := len(subUTF16) * 2
	printByteLen := len(printUTF16) * 2

	// Header: ReparseTag(4) + ReparseDataLength(2) + Reserved(2) = 8 bytes
	// MountPoint header: SubOffset(2) + SubLen(2) + PrintOffset(2) + PrintLen(2) = 8 bytes
	// PathBuffer: subUTF16 + NUL(2) + printUTF16 + NUL(2)
	pathBufLen := subByteLen + 2 + printByteLen + 2
	reparseDataLen := 8 + pathBufLen
	buf := make([]byte, 8+reparseDataLen)

	binary.LittleEndian.PutUint32(buf[0:4], ioReparseTagMountPoint)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(reparseDataLen))
	binary.LittleEndian.PutUint16(buf[6:8], 0)

	binary.LittleEndian.PutUint16(buf[8:10], 0)
	binary.LittleEndian.PutUint16(buf[10:12], uint16(subByteLen))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(subByteLen+2))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(printByteLen))

	offset := 16
	for _, r := range subUTF16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	offset += 2 // NUL terminator
	for _, r := range printUTF16 {
		binary.LittleEndian.PutUint16(buf[offset:offset+2], r)
		offset += 2
	}
	return buf
}

func readLink(linkPath string) (string, error) {
	target, err := os.Readlink(linkPath)
	if err != nil {
		return "", err
	}
	target = strings.TrimPrefix(target, `\??\`)
	return target, nil
}

func removeLink(linkPath string) error {
	return os.Remove(linkPath)
}
