package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestVersionAndReleases(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Version) {
		t.Fatalf("Version %q is not MAJOR.MINOR.PATCH", Version)
	}
	if len(Releases) == 0 || Releases[0].Version != Version {
		t.Fatal("Releases[0] must describe the current Version")
	}
	if ReleaseName() != "First Release" && Version == "1.0.0" {
		t.Fatalf("release name %q", ReleaseName())
	}
	seen := map[string]bool{}
	for _, r := range Releases {
		if seen[r.Version] || r.Name == "" || len(r.Notes) == 0 ||
			!regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(r.Date) {
			t.Fatalf("bad release entry %+v", r)
		}
		seen[r.Version] = true
	}
	if got := VersionString(); got != Version+` "`+ReleaseName()+`"` {
		t.Fatalf("VersionString %q", got)
	}
	rep := strings.Join(VersionReport("/x/kf.json"), "\n")
	for _, want := range []string{AppName + " " + Version, "Release:     " + ReleaseName(), "Platform:", "Go:", "/x/kf.json"} {
		if !strings.Contains(rep, want) {
			t.Fatalf("version report lacks %q:\n%s", want, rep)
		}
	}
}

func TestReadmeAndHelpMentionVersion(t *testing.T) {
	if !strings.Contains(string(helpText), "KOOPER FILE "+Version) {
		t.Fatalf("help.txt does not show version %s", Version)
	}
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Skip("README.md not present")
	}
	if !strings.Contains(string(data), Version) {
		t.Fatalf("README.md does not mention version %s", Version)
	}
}

func TestWhatsNewAndAbout(t *testing.T) {
	left, right := fixture(t)
	h := start(t, left, right, 80, 25)
	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyLeft, 0, 0) // Help
	h.want("What's new in " + Version)
	h.typeText("w")
	h.want("What's new in " + AppName + " " + Version)
	h.want("Version " + Version + " — " + ReleaseName())
	h.key(tcell.KeyEscape, 0, 0)

	h.key(tcell.KeyEscape, 0, 0)
	h.key(tcell.KeyLeft, 0, 0)
	h.typeText("a")
	h.want("About " + AppName)
	h.want(AppName + " " + VersionString())
	h.want("Platform:")
	h.key(tcell.KeyEscape, 0, 0)
}
