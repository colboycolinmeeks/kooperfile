// Package config loads and saves the Kooper File settings.
//
// Kooper File keeps a JSON file in the user's config directory; the KF_CFG
// environment variable overrides its location.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// EnvVar names the environment variable that overrides the config location.
// DOS-COMPAT: replaces STS_CFG=[d:][path](filename.ext).
const EnvVar = "KF_CFG"

// Colour schemes.
const (
	SchemeClassic = "classic" // exact CGA RGB values, as in the original
	SchemeANSI    = "ansi"    // the terminal's own 16 ANSI colours
	SchemeMono    = "mono"    // black and white
)

// Display modes.
const (
	DisplayClassic = "classic" // fixed 80x25 page, centred in the terminal
	DisplayFull    = "full"    // stretch to fill the terminal
)

// Date formats.
const (
	DateMDY = "mdy" // 06-24-93, as in the original
	DateDMY = "dmy" // 24-06-93
	DateISO = "iso" // 1993-06-24 (shown as 93-06-24 when space is tight)
)

// UserFunc is one "favorite tool" (FreeCommander's name for a user-defined
// program), run from Tools > Favorite tools or Alt+1..Alt+0.
//
// Command is run through the shell. These placeholders are expanded, each
// quoted for the shell:
//
//	%f  full path of the highlighted file
//	%n  name of the highlighted file
//	%d  directory of the hooked (active) side
//	%o  directory of the un-hooked (other) side
//	%m  full paths of all selected items (or the highlighted one if none)
type UserFunc struct {
	Label   string `json:"label"`
	Command string `json:"command"`
	Pause   bool   `json:"pause"` // wait for a key before returning
}

// Launcher associates a file extension with a program, used by Enter
// (File > Open) before the desktop's own file associations. Command is run
// in the foreground through the shell with the same placeholders as
// UserFunc, so terminal programs work.
type Launcher struct {
	Ext     string `json:"ext"` // without the dot, e.g. "doc"
	Command string `json:"command"`
}

// Archiver drives an external program for an archive format Kooper File
// cannot handle itself (FreeCommander's archiver plugins). In the commands
// %a is the archive, %m the files to add or delete, and %d the directory to
// extract into (commands also run in that directory).
type Archiver struct {
	Ext     string `json:"ext"` // e.g. "lzh", "arj", "7z"
	Create  string `json:"create,omitempty"`
	Extract string `json:"extract,omitempty"`
	List    string `json:"list,omitempty"`
	Test    string `json:"test,omitempty"`
	Delete  string `json:"delete,omitempty"`
	Add     string `json:"add,omitempty"`
}

// Favorite is one entry of the Favorites menu: a folder for the active
// panel and, optionally, one for the other panel.
type Favorite struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Other string `json:"other,omitempty"`
}

// Size formats of the file windows.
const (
	SizeShort = "short" // 20 KB, 5.5 MB, as Finder shows sizes
	SizeBytes = "bytes" // 20,457, as FreeCommander shows them
)

// Enter actions for files.
const (
	EnterOpen = "open" // launcher, else the desktop's associated program
	EnterView = "view" // the internal viewer
	EnterEdit = "edit" // the editor
)

// MaxUserFuncs is the number of favorite tool slots (Alt+1..Alt+0).
const MaxUserFuncs = 10

// Config is the saved setup.
type Config struct {
	Scheme         string     `json:"scheme"`
	Display        string     `json:"display"`
	Editor         string     `json:"editor"`
	Shell          string     `json:"shell"`
	PrintCommand   string     `json:"print_command"`
	CompareCommand string     `json:"compare_command"`
	DateFormat     string     `json:"date_format"`
	SizeFormat     string     `json:"size_format"`
	Clock24        bool       `json:"clock_24h"`
	ShowHidden     bool       `json:"show_hidden"`
	UseTrash       bool       `json:"use_trash"`
	ConfirmErase   bool       `json:"confirm_delete"`
	ConfirmOver    bool       `json:"confirm_overwrite"`
	EnterAction    string     `json:"enter_action"`
	LeftSort       string     `json:"left_sort"`
	RightSort      string     `json:"right_sort"`
	RestoreDirs    bool       `json:"restore_dirs"`
	SaveHistory    bool       `json:"save_history"`
	LeftDir        string     `json:"left_dir,omitempty"`
	RightDir       string     `json:"right_dir,omitempty"`
	Favorites      []Favorite `json:"favorites"`
	UserFuncs      []UserFunc `json:"favorite_tools"`
	Launchers      []Launcher `json:"launchers"`
	Archivers      []Archiver `json:"archivers"`
	path           string
}

// Default returns the built-in setup.
func Default() *Config {
	return &Config{
		Scheme:       SchemeClassic,
		Display:      DisplayFull,
		DateFormat:   DateMDY,
		SizeFormat:   SizeShort,
		UseTrash:     true,
		ConfirmErase: true,
		ConfirmOver:  true,
		SaveHistory:  true,
		EnterAction:  EnterOpen,
		LeftSort:     "name",
		RightSort:    "name",
		UserFuncs:    defaultUserFuncs(),
		Archivers:    defaultArchivers(),
	}
}

// defaultArchivers uses 7-Zip for the formats it reads, plus lha and arj.
// DOS-COMPAT: ARC, PAK and ZOO have no maintained tools; add entries here
// if you still have them.
func defaultArchivers() []Archiver {
	sz := func(ext string) Archiver {
		return Archiver{
			Ext: ext, Create: "7z a %a %m", Extract: "7z x -y %a", List: "7z l %a",
			Test: "7z t %a", Delete: "7z d %a %m", Add: "7z u %a %m",
		}
	}
	return []Archiver{
		sz("7z"),
		sz("xz"),
		sz("bz2"),
		{Ext: "lzh", Create: "lha a %a %m", Extract: "lha x %a", List: "lha l %a", Test: "lha t %a", Delete: "lha d %a %m", Add: "lha u %a %m"},
		{Ext: "arj", Create: "arj a %a %m", Extract: "arj x -y %a", List: "arj l %a", Test: "arj t %a", Delete: "arj d %a %m", Add: "arj u %a %m"},
		{Ext: "rar", Extract: "unrar x -y %a", List: "unrar l %a", Test: "unrar t %a"},
	}
}

// Launcher returns the launch command for a file extension.
func (c *Config) Launcher(ext string) (Launcher, bool) {
	for _, l := range c.Launchers {
		if strings.EqualFold(strings.TrimPrefix(l.Ext, "."), ext) {
			return l, true
		}
	}
	return Launcher{}, false
}

// Archiver returns the external archiver for an extension.
func (c *Config) Archiver(ext string) (Archiver, bool) {
	for _, a := range c.Archivers {
		if strings.EqualFold(strings.TrimPrefix(a.Ext, "."), ext) {
			return a, true
		}
	}
	return Archiver{}, false
}

func defaultUserFuncs() []UserFunc {
	if runtime.GOOS == "windows" {
		return []UserFunc{
			{Label: "Directory listing", Command: "dir %d", Pause: true},
			{Label: "Checksum (SHA-256)", Command: "certutil -hashfile %f SHA256", Pause: true},
		}
	}
	return []UserFunc{
		{Label: "Disk usage of directory", Command: "du -sh %d", Pause: true},
		{Label: "File type", Command: "file %f", Pause: true},
		{Label: "Checksum (SHA-256)", Command: "shasum -a 256 %m", Pause: true},
	}
}

// CompareCmd returns the command used by File > Compare files, with %1
// and %2 standing for the two files.
func (c *Config) CompareCmd() string {
	if c.CompareCommand != "" {
		return c.CompareCommand
	}
	if runtime.GOOS == "windows" {
		return "fc %1 %2"
	}
	return "diff -u %1 %2 | less"
}

// Path returns where the config is read from and saved to.
func Path() string {
	if p := os.Getenv(EnvVar); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "kooperfile", "kf.json")
}

// Dir returns the directory holding the config file; the comments store and
// an optional user help file (kf.hlp) live there too.
func (c *Config) Dir() string { return filepath.Dir(c.path) }

// File returns the path the config was loaded from.
func (c *Config) File() string { return c.path }

// Load reads the config at path. A missing file yields the defaults.
func Load(path string) (*Config, error) {
	c := Default()
	c.path = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.path = path
	c.normalise()
	return c, nil
}

func (c *Config) normalise() {
	if len(c.UserFuncs) > MaxUserFuncs {
		c.UserFuncs = c.UserFuncs[:MaxUserFuncs]
	}
	switch c.Scheme {
	case SchemeClassic, SchemeANSI, SchemeMono:
	default:
		c.Scheme = SchemeClassic
	}
	switch c.Display {
	case DisplayClassic, DisplayFull:
	default:
		c.Display = DisplayFull
	}
	switch c.DateFormat {
	case DateMDY, DateDMY, DateISO:
	default:
		c.DateFormat = DateMDY
	}
	if c.SizeFormat != SizeBytes {
		c.SizeFormat = SizeShort
	}
	switch c.EnterAction {
	case EnterOpen, EnterView, EnterEdit:
	default:
		c.EnterAction = EnterOpen
	}
}

// Save writes the config atomically.
func (c *Config) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// SetPath changes where Save writes (used by tests).
func (c *Config) SetPath(p string) { c.path = p }
