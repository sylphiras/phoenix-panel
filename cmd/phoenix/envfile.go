package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

// envFile edits a .env file in place: existing keys keep their position and
// comments are preserved; new keys are appended.
type envFile struct {
	path  string
	lines []string
}

func readEnvFile(path string) (*envFile, error) {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	f := &envFile{path: path}
	// Files saved by Windows editors may start with a byte order mark and
	// use CRLF line endings; the file is written back with LF.
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	if len(b) > 0 {
		f.lines = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
	return f, nil
}

func envKey(line string) string {
	line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
	if line == "" || strings.HasPrefix(line, "#") {
		return ""
	}
	k, _, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}
	return strings.TrimSpace(k)
}

// Get returns the current value of key (unquoted), if set.
func (f *envFile) Get(key string) (string, bool) {
	for _, l := range f.lines {
		if envKey(l) == key {
			_, v, _ := strings.Cut(l, "=")
			v = strings.TrimSpace(v)
			if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
				v = v[1 : len(v)-1]
				v = strings.ReplaceAll(v, `\"`, `"`)
			}
			return v, true
		}
	}
	return "", false
}

// quoteEnv quotes a value when it needs it, as Pterodactyl's
// EnvironmentWriterTrait does.
func quoteEnv(v string) string {
	if v == "" {
		return ""
	}
	if strings.ContainsAny(v, " #\"'$\\=") {
		return `"` + strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `"`, `\"`) + `"`
	}
	return v
}

// Set changes or adds key.
func (f *envFile) Set(key, value string) {
	line := key + "=" + quoteEnv(value)
	for i, l := range f.lines {
		if envKey(l) == key {
			f.lines[i] = line
			return
		}
	}
	f.lines = append(f.lines, line)
}

// Save writes the file with mode 0600 (it holds secrets).
func (f *envFile) Save() error {
	if err := os.WriteFile(f.path, []byte(strings.Join(f.lines, "\n")+"\n"), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", f.path, err)
	}
	return nil
}
