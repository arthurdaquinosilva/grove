package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	c, err := Parse(strings.NewReader(`
# a comment
theme = "light"   # after a value
tab = 'branches'
graph = "lines"
graph_dot = "U+E1CF"
ignore_whitespace = true
context = 8
tree = false
refresh = "5s"
command.t = "make test # not a comment"
command.L = "git log -1 {commit}"
command.1 = "echo one"
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != "light" || c.Tab != "branches" || c.Graph != "lines" || c.GraphDot != "\uE1CF" || c.IgnoreSpace == nil || !*c.IgnoreSpace || c.Context != 8 ||
		c.Tree == nil || *c.Tree || c.Refresh != 5*time.Second || c.NoRefresh {
		t.Errorf("%+v", c)
	}
	want := []Command{{"1", "echo one"}, {"L", "git log -1 {commit}"}, {"t", "make test # not a comment"}}
	if len(c.Commands) != len(want) {
		t.Fatalf("commands: %+v", c.Commands)
	}
	for i := range want {
		if c.Commands[i] != want[i] {
			t.Errorf("command %d: %+v, want %+v", i, c.Commands[i], want[i])
		}
	}
	if c, err := Parse(strings.NewReader(`refresh = "off"`)); err != nil || !c.NoRefresh {
		t.Errorf("off: %+v %v", c, err)
	}
}

func TestParseRefuses(t *testing.T) {
	for _, bad := range []string{
		`theme = dark`,
		`cards = "round"`,
		`tab = "files"`,
		`graph = "curves"`,
		`graph_dot = ""`,
		`graph_dot = " "`,
		`graph_dot = "●●"`,
		`graph_dot = "世"`,
		`graph_dot = "U+4E16"`,
		`graph_dot = "U+1B"`,
		`graph_dot = "U+0301"`,
		`graph_dot = "U+D800"`,
		`graph_dot = "U+110000"`,
		`graph_dot = "U+dot"`,
		"graph_dot = \"\xff\"",
		`context = 0`,
		`context = 51`,
		`tree = yes`,
		`refresh = "10ms"`,
		`refresh = "2h"`,
		`command.tt = "x"`,
		`command.! = "x"`,
		`command.t = ""`,
		`colour = "x"`,
		`theme = "a"` + "\n" + `theme = "b"`,
		`just words`,
	} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// graph_dot takes the character itself or its code.
func TestGraphDot(t *testing.T) {
	for in, want := range map[string]string{"●": "●", "*": "*", "U+25CF": "●", "U+e1cf": "\uE1CF", "\uE1CF": "\uE1CF"} {
		if c, err := Parse(strings.NewReader(`graph_dot = "` + in + `"`)); err != nil || c.GraphDot != want {
			t.Errorf("%q: %q %v, want %q", in, c.GraphDot, err, want)
		}
	}
}

// The template parses, and sets nothing: every line is a comment.
func TestTemplate(t *testing.T) {
	c, err := Parse(strings.NewReader(Template))
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != "" || c.Tab != "" || len(c.Commands) != 0 {
		t.Errorf("the template sets %+v", c)
	}
	// Uncommented, every example is valid.
	var lines []string
	for _, l := range strings.Split(Template, "\n") {
		k, _, ok := strings.Cut(strings.TrimPrefix(l, "# "), " = ")
		if strings.HasPrefix(l, "# ") && ok && !strings.Contains(k, " ") {
			lines = append(lines, strings.TrimPrefix(l, "# "))
		}
	}
	if _, err := Parse(strings.NewReader(strings.Join(lines, "\n"))); err != nil {
		t.Errorf("the template's examples: %v", err)
	}
}

func TestLoadAndWriteTemplate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grove", "config.toml")
	if c, err := Load(path); err != nil || c.Theme != "" {
		t.Fatalf("a missing file: %+v %v", c, err)
	}
	if err := WriteTemplate(path); err != nil {
		t.Fatal(err)
	}
	if err := WriteTemplate(path); err == nil {
		t.Error("WriteTemplate overwrote the file")
	}
	if err := os.WriteFile(path, []byte("tab = 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("a bad file: %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(Template)
	f.Add("command.t = \"x\"\ncontext = 3")
	f.Fuzz(func(t *testing.T, s string) {
		Parse(strings.NewReader(s))
	})
}
