// Command kf is Kooper File, a twin-window terminal file manager modelled
// on the 1993 DOS program Stereo Shell.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/gdamore/tcell/v2"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kf:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		mono    = flag.Bool("mono", false, "black and white display")
		ansi    = flag.Bool("ansi", false, "use the terminal's own 16 colours instead of exact VGA colours")
		classic = flag.Bool("classic", false, "classic 80x25 page, centred in the terminal")
		full    = flag.Bool("full", false, "fill the whole terminal")
		cfgPath = flag.String("config", "", "settings file to use (default $"+config.EnvVar+" or the user config dir)")
		cwdFile = flag.String("cwd-file", "", "write the active folder to this file on exit")
		version = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: kf [options] [left-dir] [right-dir]\n\n%s K%s - twin-window file manager.\n\nOptions:\n", ui.AppName, ui.Version)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *version {
		fmt.Printf("kf (%s) %s\n", ui.AppName, ui.Version)
		return nil
	}
	if flag.NArg() > 2 {
		flag.Usage()
		os.Exit(2)
	}

	path := *cfgPath
	if path == "" {
		path = config.Path()
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}

	opt := ui.Options{Left: flag.Arg(0), Right: flag.Arg(1), CwdFile: *cwdFile}
	switch {
	case *mono || os.Getenv("NO_COLOR") != "":
		opt.Scheme = config.SchemeMono
	case *ansi:
		opt.Scheme = config.SchemeANSI
	}
	switch {
	case *classic:
		opt.Display = config.DisplayClassic
	case *full:
		opt.Display = config.DisplayFull
	}

	scr, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := scr.Init(); err != nil {
		return err
	}
	defer scr.Fini()
	return ui.New(scr, cfg, opt).Run()
}
