//go:build !darwin && !windows

package discover

func defaultSystemPaths() []string {
	return []string{"/usr/lib/jvm", "/usr/java"}
}
