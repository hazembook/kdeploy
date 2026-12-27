package cmd

import (
	"strings"
	"testing"

	"github.com/hazembook/kdeploy/pkg/detect"
)

func windowsImage(version string) detect.ScannedImage {
	return detect.ScannedImage{
		Filename: "Windows-" + version + ".iso",
		OS: detect.ImageInfo{
			OSVariant:   version,
			Distro:      "windows",
			Release:     version[3:],
			Provisioner: detect.ProvisionerWindowsUnattend,
		},
	}
}

func TestApplyWindowsDefaults(t *testing.T) {
	opts := DeployOptions{
		Name:     "winqa",
		RAM:      "2048",
		CPUs:     "2",
		Size:     "20G",
		Password: "secret",
	}
	win11 := applyWindowsDefaults(opts, windowsImage("win11").OS)
	if win11.Size != "64G" || win11.RAM != "4096" {
		t.Errorf("win11 defaults = %+v", win11)
	}
	if win11.WindowsUser == "" {
		t.Error("win11 username not derived")
	}

	win7 := applyWindowsDefaults(opts, windowsImage("win7").OS)
	if win7.Size != "20G" || win7.RAM != "2048" {
		t.Errorf("win7 defaults = %+v", win7)
	}

	bigger := opts
	bigger.Size = "100G"
	bigger.RAM = "8192"
	bigger.WindowsUser = "alice"
	got := applyWindowsDefaults(bigger, windowsImage("win11").OS)
	if got.Size != "100G" || got.RAM != "8192" || got.WindowsUser != "alice" {
		t.Errorf("explicit values overwritten: %+v", got)
	}

	linux := applyWindowsDefaults(opts, detect.ImageInfo{Distro: "rocky", Release: "10"})
	if linux.Size != "20G" || linux.RAM != "2048" {
		t.Errorf("linux options changed: %+v", linux)
	}
}

func TestValidateDeployOptionsForImageWindows(t *testing.T) {
	opts := DeployOptions{
		Name:        "winqa",
		RAM:         "4096",
		Size:        "64G",
		Password:    "secret",
		WindowsUser: "alice",
		Network:     "default",
	}
	image := windowsImage("win11")
	if err := validateDeployOptionsForImage(opts, image); err != nil {
		t.Fatalf("valid Windows options rejected: %v", err)
	}

	bad := opts
	bad.IP = "192.168.0.110/24"
	if err := validateDeployOptionsForImage(bad, image); err == nil {
		t.Error("static IP accepted for Windows")
	}

	bad = opts
	bad.Size = "20G"
	if err := validateDeployOptionsForImage(bad, image); err == nil {
		t.Error("too-small disk accepted for Windows 11")
	}

	bad = opts
	bad.RAM = "2048"
	if err := validateDeployOptionsForImage(bad, image); err == nil {
		t.Error("too-small RAM accepted for Windows 11")
	}

	bad = opts
	bad.Packages = []string{"nginx"}
	if err := validateDeployOptionsForImage(bad, image); err == nil {
		t.Error("cloud-init package accepted for Windows")
	}

	bad = opts
	bad.Password = ""
	if err := validateDeployOptionsForImage(bad, image); err == nil {
		t.Error("empty Windows password accepted")
	}
}

func TestPreparedWindowsImageOptions(t *testing.T) {
	image := detect.ScannedImage{
		Filename: "win11-marbello-golden.qcow2",
		OS: detect.ImageInfo{
			OSVariant:   "win11",
			Distro:      "windows",
			Release:     "11",
			Provisioner: detect.ProvisionerWindowsImage,
		},
	}
	opts := DeployOptions{
		Name:    "golden",
		RAM:     "4096",
		Size:    "64G",
		Network: "default",
	}
	opts = applyWindowsDefaults(opts, image.OS)
	if err := validateDeployOptionsForImage(opts, image); err != nil {
		t.Fatalf("prepared image options rejected without password/user: %v", err)
	}
	rows := strings.Join(reviewRows(opts, image), "|")
	if !strings.Contains(rows, "Mode|golden image") || !strings.Contains(rows, "Console|kdeploy view golden") {
		t.Errorf("prepared image review rows = %s", rows)
	}
	if strings.Contains(rows, "User|") || strings.Contains(rows, "SSH|") {
		t.Errorf("prepared image review rows leaked ISO/SSH fields: %s", rows)
	}
}

func TestValidateProductKey(t *testing.T) {
	if err := ValidateProductKey(""); err != nil {
		t.Errorf("empty key rejected: %v", err)
	}
	if err := ValidateProductKey("abcde-fghij-klmno-pqrst-uvwxy"); err != nil {
		t.Errorf("valid key rejected: %v", err)
	}
	if err := ValidateProductKey("bad-key"); err == nil {
		t.Error("bad key accepted")
	}
}
