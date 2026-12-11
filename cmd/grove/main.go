// Command grove is a terminal UI for git that explains what it shows.
package main

import (
	_ "github.com/arthurdaquinosilva/tuikit/termsetup" // first: see its doc

	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/grove/internal/repo"
	"github.com/arthurdaquinosilva/grove/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/style"
)

var version = "dev"

func main() {
	theme := flag.String("theme", "", "colour `theme`: "+strings.Join(style.Names(), ", ")+" (default dark; mono under NO_COLOR)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: grove [flags] [path]\n\nflags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("grove", version)
		return
	}
	if err := style.Configure(*theme); err != nil {
		fmt.Fprintln(os.Stderr, "grove:", err)
		os.Exit(2)
	}
	dir := "."
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	info, err := repo.Open(dir)
	if err != nil && !errors.Is(err, repo.ErrNotRepo) {
		fmt.Fprintln(os.Stderr, "grove:", err)
		os.Exit(1)
	}
	opts := ui.Options{Version: version, Repo: info, InRepo: err == nil}
	if _, err := tea.NewProgram(ui.New(opts), tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "grove:", err)
		os.Exit(1)
	}
}
