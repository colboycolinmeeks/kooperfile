package ui

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Version is the Kooper File release number (semantic versioning). Bump it,
// and add an entry at the top of Releases, for every release. The Makefile
// reads it from this file.
const Version = "1.1.0"

// RepoURL is the project's home on GitHub.
const RepoURL = "https://github.com/colboycolinmeeks/kooperfile"

// BuildDate is set at build time by the Makefile
// (-ldflags "-X github.com/colboycolinmeeks/kooperfile/internal/ui.BuildDate=...").
var BuildDate = ""

// Release describes one version for the "What's new" screen.
type Release struct {
	Version string
	Name    string
	Date    string
	Notes   []string
}

// Releases lists every release, newest first. Releases[0] must be Version.
var Releases = []Release{
	{
		Version: "1.1.0",
		Name:    "Easy Rename",
		Date:    "2026-12-17",
		Notes: []string{
			"── Dialogs ──",
			"  • Rename, new folder, go to folder, new file, comments and the other",
			"    questions now open in a box in the middle of the screen instead of",
			"    on the bottom lines. Esc, [ Cancel ] or the right mouse button",
			"    cancels; Enter or [ OK ] confirms.",
			"  • The command line and the quick filter stay on the bottom lines, so",
			"    the file list stays in view.",
			"",
			"── Rename ──",
			"  • Rename (F2) starts with the name selected but not the dot and the",
			"    extension: type to replace the whole name and keep the extension.",
			"  • Left goes to the start of the name and Right to its end, dropping",
			"    the selection; Backspace or Delete removes the selected text.",
			"  • Folders and names such as .bashrc are selected whole.",
			"  • Copying or moving one item within its own folder (F5/F6) selects",
			"    just the name in the target, the same way.",
			"  • Input fields are easier to read: white on blue, with selected text",
			"    in black on grey.",
			"",
			"── Selecting ──",
			"  • Selected files and folders have a green background, so they are easy",
			"    to see; under the cursor they are light green on black.",
			"",
			"── Keys ──",
			"  • Space selects the file found by a quick search; it used to be taken",
			"    as part of the search, so nothing was selected.",
			"  • Ctrl+O opens the sort menu: N, E, D or S. macOS keeps Ctrl+F3 to",
			"    Ctrl+F6 for itself, so they may not reach kf on a Mac.",
		},
	},
	{
		Version: "1.0.0",
		Name:    "First Release",
		Date:    "2026-12-04",
		Notes: []string{
			"The first public release of Kooper File.",
			"",
			"── The screen ──",
			"  • The Stereo Shell 4.10 look: blue and red file windows and the shared",
			"    centre folder window, in classic VGA colours, the terminal's own",
			"    16 colours (--ansi) or black and white (--mono, NO_COLOR).",
			"  • Fill the terminal, or the classic 80x25 page (F11); one or two",
			"    panels (F10).",
			"  • File windows show dates, times or comments (F9); quick view (Ctrl+Q).",
			"",
			"── Commands and keys ──",
			"  • FreeCommander XE's menus, commands and shortcuts; Esc opens the",
			"    menu bar.",
			"  • Copy, move, delete to the trash, delete permanently and wipe, in the",
			"    background with a progress bar.",
			"  • Rename and multi rename, new folders (a|b, a/b/c), attributes, comments.",
			"  • Select by group, extension or name; save and restore the selection.",
			"  • Quick search, filters, favorites, history, tree and go to folder.",
			"",
			"── Tools ──",
			"  • Search by name, text, date, size and duplicates.",
			"  • Compare and synchronize folders; compare files.",
			"  • zip, tar and tar.gz built in; 7z, rar and others through external",
			"    programs.",
			"  • Checksums and verify, split and combine.",
			"  • The viewer (F3) with search, hex and print; edit with your own",
			"    editor (F4).",
			"  • A command line (Ctrl+Space), a shell (Ctrl+D) and favorite tools.",
			"",
			"── Also ──",
			"  • Mouse support: click, double-click, middle-button select, context",
			"    menu and wheel.",
			"  • Settings (F12), backup and restore of all settings, kf --cwd-file.",
			"  • Help > What's new (this screen) and Help > About; kf --version on the",
			"    command line.",
		},
	},
}

// ReleaseName is the name of the current release, e.g. "First Release".
func ReleaseName() string {
	for _, r := range Releases {
		if r.Version == Version {
			return r.Name
		}
	}
	return ""
}

// ReleaseDate is the date of the current release (YYYY-MM-DD).
func ReleaseDate() string {
	for _, r := range Releases {
		if r.Version == Version {
			return r.Date
		}
	}
	return ""
}

// VersionString is the one-line version, e.g. `1.0.0 "First Release"`.
func VersionString() string {
	if n := ReleaseName(); n != "" {
		return fmt.Sprintf("%s %q", Version, n)
	}
	return Version
}

// BuildInfo describes the binary: the git commit it was built from (when
// Go recorded it), the build date, the Go version and the platform.
type BuildInfo struct {
	Commit    string // short commit hash, "" if unknown
	Dirty     bool   // built from a working tree with uncommitted changes
	BuildDate string
	GoVersion string
	Platform  string
}

// GetBuildInfo collects the build information for this binary.
func GetBuildInfo() BuildInfo {
	bi := BuildInfo{BuildDate: BuildDate, GoVersion: runtime.Version(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	if info, ok := debug.ReadBuildInfo(); ok {
		// `go install …@version` records the module version but no git
		// details; a pseudo-version such as v1.0.1-0.2026…-abcdef123456
		// still names the commit.
		if v := info.Main.Version; v != "" && v != "(devel)" {
			bi.Commit = v + " (go install)"
		}
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				bi.Commit = s.Value
				if len(bi.Commit) > 12 {
					bi.Commit = bi.Commit[:12]
				}
			case "vcs.modified":
				bi.Dirty = s.Value == "true"
			case "vcs.time":
				if bi.BuildDate == "" {
					bi.BuildDate = s.Value + " (commit time)"
				}
			}
		}
	}
	return bi
}

// VersionReport is the text printed by `kf --version` and shown by
// Help > About. settings is the settings file in use.
func VersionReport(settings string) []string {
	bi := GetBuildInfo()
	unknown := func(s string) string {
		if s == "" {
			return "unknown"
		}
		return s
	}
	commit := unknown(bi.Commit)
	if bi.Dirty {
		commit += " (modified)"
	}
	return []string{
		AppName + " " + VersionString(),
		"A twin-window file manager for the terminal: the Stereo Shell",
		"screen, with FreeCommander XE's commands, menus and keys.",
		"",
		"  Version:     " + Version,
		"  Release:     " + unknown(ReleaseName()),
		"  Released:    " + unknown(ReleaseDate()),
		"  Commit:      " + commit,
		"  Built:       " + unknown(bi.BuildDate),
		"  Go:          " + bi.GoVersion,
		"  Platform:    " + bi.Platform,
		"  Settings:    " + settings,
		"",
		"Copyright 2026 Colin Meeks. Licensed under the Apache License 2.0.",
		"Source, releases and issues:",
		"  " + RepoURL,
	}
}

// whatsNewLines renders Releases for Help > What's new.
func whatsNewLines() []string {
	var out []string
	for i, r := range Releases {
		if i > 0 {
			out = append(out, "")
		}
		title := fmt.Sprintf("Version %s — %s (%s)", r.Version, r.Name, r.Date)
		out = append(out, title, strings.Repeat("═", len([]rune(title))), "")
		out = append(out, r.Notes...)
	}
	return out
}

// whatsNew is Help > What's new.
func (a *App) whatsNew() {
	a.runList(&listBox{title: "What's new in " + AppName + " " + Version, items: whatsNewLines(), full: true, footer: "Esc = close"})
}

// about is Help > About.
func (a *App) about() {
	a.info("About "+AppName, append(VersionReport(a.cfg.File()), "",
		"Help > What's new lists the changes in this version.")...)
}
