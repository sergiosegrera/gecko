// Command gecko is a small viewer for the changes in a git repository. Outside
// one, it browses the files.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"

	tea "charm.land/bubbletea/v2"
)

// version is set by the release build.
var version = "dev"

func versionString() string {
	if info, ok := debug.ReadBuildInfo(); version == "dev" && ok && info.Main.Version != "" {
		return info.Main.Version // set by go install
	}
	return version
}

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	theme := flag.String("theme", "auto", "auto, dark or light")
	follow := flag.Bool("follow", false, "start in follow mode")
	icons := flag.Bool("icons", true, "show file icons (needs a Nerd Font)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: gecko [flags] [dir]")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("gecko", versionString())
		return
	}

	dir := "."
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gecko:", err)
		os.Exit(1)
	}

	debug.SetGCPercent(50) // trade a little CPU for a smaller heap

	m := NewModel(repo)
	m.follow, m.icons, m.async = *follow && !repo.Plain, *icons, true
	switch *theme {
	case "dark":
		m.theme, m.auto = darker, false
	case "light":
		m.theme, m.auto = light, false
	case "auto":
	default:
		fmt.Fprintln(os.Stderr, "gecko: -theme must be auto, dark or light")
		os.Exit(2)
	}

	_, err = tea.NewProgram(m).Run()
	m.seen.Save()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gecko:", err)
		os.Exit(1)
	}
}
