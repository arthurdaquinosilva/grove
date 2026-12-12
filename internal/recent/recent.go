// Package recent remembers the repositories grove opened, newest first,
// for switching between them (ctrl+r), as lazygit does.
package recent

import (
	"os"
	"path/filepath"
	"strings"
)

// Max is how many repositories the list keeps.
const Max = 20

// DefaultFile is where the list lives: grove/recent in the user's config
// directory, or "" when there is none.
func DefaultFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "grove", "recent")
}

// Load reads the list in file: one absolute path per line, newest first.
// A missing or unreadable file is an empty list.
func Load(file string) []string {
	if file == "" {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && filepath.IsAbs(l) && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	if len(out) > Max {
		out = out[:Max]
	}
	return out
}

// Add puts root first in the list in file, writing it through a
// temporary file so a crash never leaves half a list.
func Add(file, root string) error {
	if file == "" || root == "" || !filepath.IsAbs(root) || strings.ContainsAny(root, "\n\r") {
		return nil
	}
	// One entry per directory, however it was reached.
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	list := []string{root}
	for _, p := range Load(file) {
		if r, err := filepath.EvalSymlinks(p); err == nil && r == root {
			continue
		}
		if p != root && len(list) < Max {
			list = append(list, p)
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".recent-*")
	if err != nil {
		return err
	}
	if _, err := tmp.WriteString(strings.Join(list, "\n") + "\n"); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file)
}
