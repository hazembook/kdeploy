package windows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVirtiofsInstallScript(t *testing.T) {
	for _, want := range []string{
		"WinFsp.Launcher",
		"FE_viofs_driver",
		"FE_vioserial_driver",
		"VirtioFsSvc",
		"MountPoint",
		"FileSystemName",
		"NTFS",
	} {
		if !strings.Contains(VirtiofsInstallScript, want) {
			t.Errorf("virtiofs install script missing %q", want)
		}
	}
}

func TestSha256File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.msi")
	if err := os.WriteFile(path, []byte("sample"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sha256File(path); got != "af2bdbe1aa9b6ec1e2ade1d694f41fc71a831d0268e9891562113d8a62add1bf" {
		t.Fatalf("sha256File = %s", got)
	}
	if got := sha256File(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("missing file returned %q", got)
	}
}
