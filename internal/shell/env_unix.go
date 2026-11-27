//go:build !windows

package shell

func applyPlatformUserEnv(_ string) error {
	return nil
}
