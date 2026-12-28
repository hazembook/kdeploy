package deployprofile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEmbeddedProfiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	profiles, err := LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := profiles["marbello-win11-qa"]
	if !ok {
		t.Fatal("embedded marbello-win11-qa profile missing")
	}
	if p.Size != "80G" || p.RAM != "4096" || p.CPUs != "2" {
		t.Fatalf("unexpected profile resources: %+v", p)
	}
	if p.ImageHint != "CLIENTENTERPRISEEVAL" || !p.Virtiofs || !p.AdminSSH {
		t.Fatalf("unexpected profile options: %+v", p)
	}
}

func TestParseRejectsUnknownFieldsAndBadVersion(t *testing.T) {
	for _, data := range []string{
		"version: 1\nname: demo\nbogus: true\n",
		"version: 2\nname: demo\n",
		"version: 1\nname: demo\nsize: 999X\n",
	} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("accepted invalid profile: %s", data)
		}
	}
}

func TestUserProfileOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	userDir := filepath.Join(dir, "kdeploy", "profiles")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "custom.yaml"), []byte("version: 1\nname: custom\nram: 8192\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	profiles, err := LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	if profiles["custom"].RAM != "8192" {
		t.Fatalf("user profile not loaded: %+v", profiles["custom"])
	}
}
