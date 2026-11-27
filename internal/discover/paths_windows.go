//go:build windows

package discover

import (
	"os"
	"path/filepath"
)

func defaultSystemPaths() []string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	vendors := []string{
		"Java",
		"Eclipse Adoptium",
		"AdoptOpenJDK",
		"Zulu",
		"Amazon Corretto",
		"Microsoft",
		"BellSoft",
		"OpenLogic",
		"GraalVM",
	}
	paths := make([]string, 0, len(vendors))
	for _, v := range vendors {
		paths = append(paths, filepath.Join(pf, v))
	}
	return paths
}
