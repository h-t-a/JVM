package download

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const maxNetrcBytes = 64 << 10 // 64 KiB

type netrcEntry struct {
	machine  string
	isDef    bool
	login    string
	password string
}

// Netrc holds parsed host credentials from a .netrc / _netrc file.
type Netrc struct {
	entries []netrcEntry
}

// ResolveNetrcPath returns $NETRC if set, else ~/.netrc (or ~/_netrc on Windows).
func ResolveNetrcPath() string {
	if env := strings.TrimSpace(os.Getenv("NETRC")); env != "" {
		return filepath.Clean(env)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		winPath := filepath.Join(home, "_netrc")
		if _, err := os.Stat(winPath); err == nil {
			return winPath
		}
	}
	return filepath.Join(home, ".netrc")
}

// LoadNetrc parses a .netrc file if present; missing files return (nil, nil).
func LoadNetrc(path string) (*Netrc, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("open netrc %s: %w", path, err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxNetrcBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read netrc %s: %w", path, err)
	}
	if len(data) > maxNetrcBytes {
		return nil, fmt.Errorf("netrc file %s exceeds %d byte limit", path, maxNetrcBytes)
	}

	tokens := tokenizeNetrc(string(data))
	var entries []netrcEntry
	var cur *netrcEntry

	flush := func() {
		if cur != nil && (cur.machine != "" || cur.isDef) && (cur.login != "" || cur.password != "") {
			entries = append(entries, *cur)
		}
		cur = nil
	}

	for i := 0; i < len(tokens); i++ {
		switch strings.ToLower(tokens[i]) {
		case "machine":
			flush()
			if i+1 < len(tokens) {
				i++
				cur = &netrcEntry{machine: strings.ToLower(tokens[i])}
			}
		case "default":
			flush()
			cur = &netrcEntry{isDef: true}
		case "login", "user":
			if cur != nil && i+1 < len(tokens) {
				i++
				cur.login = tokens[i]
			}
		case "password", "passwd":
			if cur != nil && i+1 < len(tokens) {
				i++
				cur.password = tokens[i]
			}
		case "macdef":
			// Skip macro body until blank line (already skipped during line tokenization).
			flush()
		}
	}
	flush()

	if len(entries) == 0 {
		return nil, nil
	}
	return &Netrc{entries: entries}, nil
}

// Lookup returns credentials matching hostname (case-insensitive) or a default entry.
func (n *Netrc) Lookup(hostname string) (login, password string, ok bool) {
	if n == nil || hostname == "" {
		return "", "", false
	}
	host := strings.ToLower(strings.TrimSpace(hostname))
	for _, e := range n.entries {
		if !e.isDef && e.machine == host {
			return e.login, e.password, true
		}
	}
	for _, e := range n.entries {
		if e.isDef {
			return e.login, e.password, true
		}
	}
	return "", "", false
}

// Secrets returns all non-empty passwords for log/error redaction.
func (n *Netrc) Secrets() []string {
	if n == nil {
		return nil
	}
	out := make([]string, 0, len(n.entries))
	for _, e := range n.entries {
		if e.password != "" {
			out = append(out, e.password)
		}
	}
	return out
}

func tokenizeNetrc(src string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := false

	lines := strings.Split(src, "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		for i := 0; i < len(line); i++ {
			ch := line[i]
			if inQuote {
				if ch == '"' {
					inQuote = false
					tokens = append(tokens, cur.String())
					cur.Reset()
				} else if ch == '\\' && i+1 < len(line) {
					i++
					cur.WriteByte(line[i])
				} else {
					cur.WriteByte(ch)
				}
				continue
			}
			if ch == '#' {
				break
			}
			if ch == '"' {
				inQuote = true
				continue
			}
			if ch == ' ' || ch == '\t' {
				if cur.Len() > 0 {
					tokens = append(tokens, cur.String())
					cur.Reset()
				}
				continue
			}
			cur.WriteByte(ch)
		}
		if !inQuote && cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	return tokens
}
