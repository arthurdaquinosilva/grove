// Command grove is a terminal UI for git that explains what it shows.
package main

import (
	_ "github.com/arthurdaquinosilva/tuikit/termsetup" // first: see its doc

	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	cfg "github.com/arthurdaquinosilva/grove/internal/config"
	"github.com/arthurdaquinosilva/grove/internal/git"
	"github.com/arthurdaquinosilva/grove/internal/recent"
	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/grove/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/style"
)

var version = "dev"

const usageText = `grove: a terminal UI for git that explains what it shows

usage:
  grove [flags] [path]     show the repository at path (default: the current directory)
  grove doctor [path]      check git and the repository, and explain what grove finds

flags:
`

// config is what the command line asks for.
type config struct {
	dir     string
	demo    bool
	debug   string
	theme   string
	cards   string
	version bool
	doctor  bool
	config  string // the config file
	initCfg bool   // write a commented config file and exit
}

// errUsage is a mistake on the command line, already reported.
var errUsage = errors.New("usage")

// parseArgs reads the command line (without the program's name), writing
// usage and mistakes to stderr.
func parseArgs(args []string, stderr io.Writer) (config, error) {
	c := config{dir: "."}
	if len(args) > 0 && args[0] == "doctor" {
		fs := flag.NewFlagSet("grove doctor", flag.ContinueOnError)
		fs.SetOutput(stderr)
		fs.Usage = func() {
			fmt.Fprint(stderr, "usage: grove doctor [path]\n\nchecks git and the repository at path, and explains what it finds; changes nothing\n")
		}
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return c, err
			}
			return c, errUsage
		}
		if fs.NArg() > 1 {
			fmt.Fprintln(stderr, "grove doctor takes at most one path (see grove doctor --help)")
			return c, errUsage
		}
		if fs.NArg() == 1 {
			c.dir = fs.Arg(0)
		}
		c.doctor = true
		return c, nil
	}
	fs := flag.NewFlagSet("grove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usageText)
		fs.PrintDefaults()
	}
	fs.BoolVar(&c.demo, "demo", false, "show a made-up repository instead of a real one")
	fs.StringVar(&c.debug, "debug", "", "log every git command grove runs, with its time, to `file`")
	fs.StringVar(&c.theme, "theme", "", "colour `theme`: "+strings.Join(style.Names(), ", ")+" (default dark; mono under NO_COLOR)")
	fs.StringVar(&c.cards, "cards", "", "card `style`: bordered, or filled (a background instead of a border)")
	fs.BoolVar(&c.version, "version", false, "print the version and exit")
	fs.StringVar(&c.config, "config", cfg.Path(), "read settings from `file`")
	fs.BoolVar(&c.initCfg, "init-config", false, "write a commented config file to start from (to --config's file) and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return c, err // asked for, not a mistake
		}
		return c, errUsage
	}
	switch {
	case fs.NArg() > 1:
		fmt.Fprintf(stderr, "grove: unexpected argument %q (see grove --help)\n", fs.Arg(1))
		return c, errUsage
	case fs.NArg() == 1 && c.demo:
		fmt.Fprintln(stderr, "grove: --demo shows a made-up repository, not a path")
		return c, errUsage
	case fs.NArg() == 1:
		c.dir = fs.Arg(0)
	}
	return c, nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run is grove, returning its exit status.
func run(args []string, stdout, stderr io.Writer) int {
	c, err := parseArgs(args, stderr)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case err != nil:
		return 2
	case c.doctor:
		return doctor(c.dir, stdout)
	case c.version:
		fmt.Fprintln(stdout, "grove", version)
		return 0
	case c.initCfg:
		if err := cfg.WriteTemplate(c.config); err != nil {
			fmt.Fprintln(stderr, "grove:", err)
			return 1
		}
		fmt.Fprintln(stdout, "wrote", c.config)
		return 0
	}
	settings, err := cfg.Load(c.config)
	if err != nil {
		fmt.Fprintln(stderr, "grove:", err)
		return 2
	}
	if c.theme == "" {
		c.theme = settings.Theme
	}
	if c.cards == "" {
		c.cards = settings.Cards
	}
	if err := style.SetCards(c.cards); err != nil {
		fmt.Fprintln(stderr, "grove:", err)
		return 2
	}
	if err := style.Configure(c.theme); err != nil {
		fmt.Fprintln(stderr, "grove:", err)
		return 2
	}
	var trace func(git.Call)
	if c.debug != "" {
		f, err := os.OpenFile(c.debug, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintln(stderr, "grove:", err)
			return 2
		}
		defer f.Close()
		logger := log.New(f, "", log.LstdFlags|log.Lmicroseconds)
		logger.Printf("grove %s in %s", version, c.dir)
		trace = tracer(logger)
	}

	opts := ui.Options{Version: version, Tree: settings.Tree != nil && *settings.Tree, Commands: settings.Commands, Interval: settings.Refresh, Dots: settings.Graph == "dots", Dot: settings.GraphDot}
	if settings.NoRefresh {
		opts.Interval = -1
	}
	for i, t := range cfg.Tabs {
		if t == settings.Tab {
			opts.Tab = i
		}
	}
	opts.DiffOpt.IgnoreSpace = settings.IgnoreSpace != nil && *settings.IgnoreSpace
	opts.DiffOpt.Context = settings.Context
	if c.demo {
		opts.Source = repo.NewDemo()
	} else {
		opts.RecentFile = recent.DefaultFile()
		src, info, err := repo.OpenTraced(c.dir, trace)
		switch {
		case err == nil:
			opts.Source = src
			_ = recent.Add(opts.RecentFile, info.Root)
		case !errors.Is(err, repo.ErrNotRepo):
			// The UI explains a directory that is not a repository; these
			// (no git, too old a git) it cannot help with.
			fmt.Fprintln(stderr, "grove:", err)
			return 1
		}
	}
	if _, err := tea.NewProgram(ui.New(opts), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintln(stderr, "grove:", err)
		return 1
	}
	return 0
}

// tracer logs each git command: its arguments, how long it took, how much
// it printed, and its error if any. Arguments are quoted, as paths and
// branch names in them come from the repository.
func tracer(l *log.Logger) func(git.Call) {
	return func(c git.Call) {
		args := make([]string, len(c.Args))
		for i, a := range c.Args {
			args[i] = quote(a)
		}
		msg := fmt.Sprintf("git %s → %d bytes in %v", strings.Join(args, " "), c.Bytes, c.Took.Round(time.Microsecond))
		if c.Truncated {
			msg += " (cut short)"
		}
		if c.Err != nil {
			msg += ": " + repo.Clean(c.Err.Error())
		}
		l.Print(msg)
	}
}

// quote leaves plain arguments alone and quotes the rest, Go-style, so a
// log line never holds a raw control character or ambiguous space.
func quote(s string) string {
	if s == "" {
		return `""`
	}
	for _, r := range s {
		if r <= ' ' || r == '"' || r == '\\' || r == 0x7f || r == 0xfffd {
			return fmt.Sprintf("%q", s)
		}
	}
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 }) {
		return s
	}
	return fmt.Sprintf("%+q", s) // non-ASCII: escaped, so bidi controls cannot reorder the line
}
