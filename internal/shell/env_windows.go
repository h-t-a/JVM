//go:build windows

package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	hwndBroadcast    = 0xffff
	wmSettingChange  = 0x001A
	smtoAbortIfHung  = 0x0002
)

// applyPlatformUserEnv safely writes jvm.cmd and configures Windows User-scope (HKCU\Environment)
// JAVA_HOME and PATH using REG_EXPAND_SZ without Admin rights and without setx's 1024-char truncation.
func applyPlatformUserEnv(jvmHome string) error {
	binDir := filepath.Join(jvmHome, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}

	// Always ensure jvm.cmd is present for CMD users alongside PowerShell.
	if cmdScript, err := InitScript(ShellCMD, jvmHome, false); err == nil {
		_ = os.WriteFile(filepath.Join(binDir, "jvm.cmd"), []byte(cmdScript), 0o755)
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open HKCU\\Environment: %w", err)
	}
	defer k.Close()

	currentLink := filepath.Join(jvmHome, "current")
	if err := k.SetExpandStringValue("JVM_HOME", jvmHome); err != nil {
		return fmt.Errorf("set HKCU JVM_HOME: %w", err)
	}
	if err := k.SetExpandStringValue("JAVA_HOME", currentLink); err != nil {
		return fmt.Errorf("set HKCU JAVA_HOME: %w", err)
	}

	existingPath, _, err := k.GetStringValue("Path")
	if err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("read HKCU Path: %w", err)
	}
	updatedPath := DeduplicatePath(existingPath, jvmHome, filepath.Join(currentLink, "bin"), ';')
	if err := k.SetExpandStringValue("Path", updatedPath); err != nil {
		return fmt.Errorf("set HKCU Path: %w", err)
	}

	broadcastEnvChange()
	return nil
}

func broadcastEnvChange() {
	user32 := syscall.NewLazyDLL("user32.dll")
	sendMsg := user32.NewProc("SendMessageTimeoutW")
	envPtr, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = sendMsg.Call(
		hwndBroadcast,
		wmSettingChange,
		0,
		uintptr(unsafe.Pointer(envPtr)),
		smtoAbortIfHung,
		1000,
		uintptr(unsafe.Pointer(&result)),
	)
}
