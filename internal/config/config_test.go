package config

import (
	"path/filepath"
	"testing"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || c.Scheme != SchemeClassic || !c.ConfirmErase {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "kf.json")
	c := Default()
	c.SetPath(p)
	c.Scheme = SchemeMono
	c.UserFuncs = []UserFunc{{Label: "x", Command: "echo %f"}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheme != SchemeMono || len(got.UserFuncs) != 1 || got.File() != p {
		t.Errorf("round trip: %+v", got)
	}
}

func TestEnvOverride(t *testing.T) {
	t.Setenv(EnvVar, "/tmp/elsewhere.json")
	if Path() != "/tmp/elsewhere.json" {
		t.Errorf("Path() = %s", Path())
	}
}
