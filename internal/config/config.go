// Package config loads grove's settings file:
//
//	$XDG_CONFIG_HOME/grove/config.toml   (~/.config/grove/config.toml)
//
// The user writes it; grove only reads it (grove --init-config writes a
// commented one to start from). Command-line flags win over it.
//
// It uses a small subset of TOML, as pulse's does: one `key = value` per
// line, `#` comments, and strings, booleans and numbers as values. grove
// has no tables or arrays to configure, so a full TOML parser (and
// dependency) would buy nothing.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// Config is the content of config.toml. Pointer fields are nil when unset.
type Config struct {
	Theme       string
	Cards       string // bordered or filled
	Tab         string // graph, changes, branches, reflog, stash or learn
	Graph       string // lines or dots; "" when unset (lines)
	GraphDot    string // the character a commit is drawn as; "" when unset (●)
	IgnoreSpace *bool
	Context     int           // diff context lines; 0 when unset
	Tree        *bool         // files as a tree
	Refresh     time.Duration // how often to look for changes made outside grove; 0 when unset
	NoRefresh   bool          // refresh = "off"
	Commands    []Command     // the ! menu, in key order
}

// Command is one entry of the ! menu: command.<key> = "<shell command>".
type Command struct {
	Key  string
	Line string
}

// Tabs are the names tab takes, in the order of grove's views.
var Tabs = []string{"graph", "changes", "branches", "reflog", "stash", "learn"}

// Template is a commented config.toml listing every setting.
const Template = `# grove configuration. Every setting is optional; command-line flags win.

# Colour theme: dark, light, colorblind or mono (no colour, also chosen by
# the NO_COLOR environment variable).
# theme = "dark"

# Cards: bordered, or filled (a background barely off the terminal's,
# instead of a border).
# cards = "bordered"

# The view grove opens on: graph, changes, branches, reflog, stash, learn.
# tab = "graph"

# The graph: "lines", with the lines that join and split the lanes, or
# "dots", each commit a dot in its branch's lane and nothing else.
# graph = "lines"

# The character a commit is drawn as in the graph, or its code ("U+25CF"),
# for a font whose ● sits off the graph's lines. The commit HEAD is on
# stays ◉.
# graph_dot = "●"

# Diffs: ignore changes in whitespace (ctrl+w), and the lines of context
# around each change ({ and }), 1 to 50.
# ignore_whitespace = false
# context = 3

# Show changed files as a tree of directories (` + "`" + `).
# tree = false

# How often grove looks for changes made outside it: a duration from
# "500ms" to "1m", or "off".
# refresh = "2s"

# Your own commands, in the menu ! opens: command.<key> = "<shell command>",
# where <key> is one letter or digit. They run in the repository's top
# directory, in your terminal. These words are replaced, shell-quoted:
#   {commit}  the selected commit's id    {short}  its short id
#   {branch}  the selected branch         {file}   the selected file's path
#   {root}    the repository's top directory
# command.t = "make test"
# command.l = "git log --stat -1 {commit}"
# command.o = "gh pr view --web {branch}"
`

// Dir is the directory of grove's config file. grove follows the XDG
// base-directory spec on every OS, macOS included, as pulse does:
// ~/.config is where terminal users look.
func Dir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "grove")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "grove")
	}
	return filepath.Join(home, ".config", "grove")
}

// Path is the default config file.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// Load reads a config file. A missing file is not an error: it yields the
// zero Config.
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	c, err := Parse(f)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse reads config.toml content.
func Parse(r io.Reader) (Config, error) {
	var c Config
	sc := bufio.NewScanner(r)
	seen := map[string]int{}
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(stripComment(sc.Text()))
		if line == "" {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("line %d: expected key = value", n)
		}
		key, raw = strings.TrimSpace(key), strings.TrimSpace(raw)
		if prev, dup := seen[key]; dup {
			return c, fmt.Errorf("line %d: %s already set on line %d", n, key, prev)
		}
		seen[key] = n
		if err := c.set(key, raw); err != nil {
			return c, fmt.Errorf("line %d: %w", n, err)
		}
	}
	sort.Slice(c.Commands, func(i, j int) bool { return c.Commands[i].Key < c.Commands[j].Key })
	return c, sc.Err()
}

// stripComment removes a # comment that is not inside a quoted string.
func stripComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote == 0 && c == '#':
			return s[:i]
		}
	}
	return s
}

func (c *Config) set(key, raw string) error {
	str := func() (string, error) {
		if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0] {
			return raw[1 : len(raw)-1], nil
		}
		return "", fmt.Errorf("%s: expected a quoted string, got %s", key, raw)
	}
	boolean := func() (*bool, error) {
		if raw != "true" && raw != "false" {
			return nil, fmt.Errorf("%s: expected true or false, got %s", key, raw)
		}
		v := raw == "true"
		return &v, nil
	}
	var err error
	switch {
	case key == "theme":
		c.Theme, err = str()
	case key == "cards":
		if c.Cards, err = str(); err == nil && c.Cards != "bordered" && c.Cards != "filled" {
			err = fmt.Errorf("cards: expected bordered or filled, got %q", c.Cards)
		}
	case key == "tab":
		if c.Tab, err = str(); err == nil && !contains(Tabs, c.Tab) {
			err = fmt.Errorf("tab: expected one of %s, got %q", strings.Join(Tabs, ", "), c.Tab)
		}
	case key == "graph":
		if c.Graph, err = str(); err == nil && c.Graph != "dots" && c.Graph != "lines" {
			err = fmt.Errorf(`graph: expected "dots" or "lines", got %q`, c.Graph)
		}
	case key == "graph_dot":
		var s string
		if s, err = str(); err == nil {
			c.GraphDot, err = dot(s)
		}
	case key == "ignore_whitespace":
		c.IgnoreSpace, err = boolean()
	case key == "tree":
		c.Tree, err = boolean()
	case key == "context":
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 50 {
			return fmt.Errorf("context: expected a number from 1 to 50, got %s", raw)
		}
		c.Context = n
	case key == "refresh":
		var s string
		if s, err = str(); err != nil {
			return err
		}
		if s == "off" {
			c.NoRefresh = true
			return nil
		}
		d, e := time.ParseDuration(s)
		if e != nil || d < 500*time.Millisecond || d > time.Minute {
			return fmt.Errorf(`refresh: expected a duration from "500ms" to "1m", or "off", got %q`, s)
		}
		c.Refresh = d
	case strings.HasPrefix(key, "command."):
		k := strings.TrimPrefix(key, "command.")
		if len(k) != 1 || !(k[0] >= 'a' && k[0] <= 'z' || k[0] >= 'A' && k[0] <= 'Z' || k[0] >= '0' && k[0] <= '9') {
			return fmt.Errorf("%s: a command's key is one letter or digit", key)
		}
		var line string
		if line, err = str(); err == nil {
			if strings.TrimSpace(line) == "" {
				return fmt.Errorf("%s: the command is empty", key)
			}
			c.Commands = append(c.Commands, Command{Key: k, Line: line})
		}
	default:
		return fmt.Errorf("unknown setting %q", key)
	}
	return err
}

// dot reads graph_dot: one character, or its code as U+25CF. It must be one
// cell wide, or it would push the graph's lines out of their lanes.
// Private-use characters are fine: a patched font may keep its dot there.
func dot(s string) (string, error) {
	char := s
	if code, ok := strings.CutPrefix(s, "U+"); ok {
		n, err := strconv.ParseUint(code, 16, 32)
		if err != nil || n > unicode.MaxRune {
			return "", fmt.Errorf("graph_dot: %q is not a character's code", s)
		}
		char = string(rune(n))
	}
	r, size := utf8.DecodeRuneInString(char)
	if size != len(char) || r == utf8.RuneError || !unicode.IsGraphic(r) && !unicode.Is(unicode.Co, r) ||
		unicode.IsSpace(r) || ansi.StringWidth(char) != 1 {
		return "", fmt.Errorf(`graph_dot: expected one character, one cell wide, or its code such as "U+25CF", got %q`, s)
	}
	return char, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// WriteTemplate creates path with Template, refusing to overwrite.
func WriteTemplate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(Template); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
