// Command gecko is a small viewer for the changes in a git repository. Outside
// one, it browses the files.
package main

import (
	"context"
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
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		// A hook must never get in the agent's way, so failures are only noted.
		if len(os.Args) == 4 {
			if err := runHook(os.Args[2], os.Args[3], os.Stdin); err != nil {
				fmt.Fprintln(os.Stderr, "gecko:", err)
			}
		}
		return
	}

	sync := flag.Bool("sync", true, "in Rex, follow the focused agent's repository (off when a dir is given)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	theme := flag.String("theme", "auto", "auto, dark or light")
	follow := flag.Bool("follow", false, "start in follow mode")
	icons := flag.Bool("icons", true, "show file icons (needs a Nerd Font)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: gecko [flags] [dir]")
		flag.PrintDefaults()
		fmt.Fprintln(os.Stderr, "config:", configPath())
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
	m.async, m.sync, m.config = true, true, configPath()
	config, configErr := readConfig(m.config)
	if configErr != nil {
		m.status, m.config = "config ignored: "+configErr.Error(), ""
		config = Config{}
	}
	// Flags given now win over the file, for this run only.
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "follow":
			config.Follow = follow
		case "icons":
			config.Icons = icons
		case "sync":
			config.Sync = sync
		case "theme":
			config.Theme = *theme
		}
	})
	switch config.Theme {
	case "", "auto", "dark", "light":
	default:
		fmt.Fprintln(os.Stderr, "gecko: -theme must be auto, dark or light")
		os.Exit(2)
	}
	m.configure(config)
	m.follow = m.follow && !repo.Plain
	// Syncing needs Rex, and naming a directory says to stay in it.
	syncFlag := false
	flag.Visit(func(f *flag.Flag) { syncFlag = syncFlag || f.Name == "sync" })
	m.sync = m.sync && os.Getenv("REX_BLOCK") != "" && (flag.NArg() == 0 || syncFlag)

	p := tea.NewProgram(m)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		watchRex(ctx, func(root string) { p.Send(followMsg{root}) })
	}()
	_, err = p.Run()
	cancel()
	<-watching // so that "rex events" does not outlive us
	m.seen.Save()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gecko:", err)
		os.Exit(1)
	}
}
