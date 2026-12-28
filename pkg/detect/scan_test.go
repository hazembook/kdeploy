package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScan(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"Rocky-10-GenericCloud-Base.latest.x86_64.qcow2",
		"noble-server-cloudimg-amd64.img",
		"debian-12-generic-amd64.qcow2",
		"Win10_22H2_English_x64v1.iso",
		"26300.9457.260913-1737.26h2_ge_release_svc_refresh_CLIENTENTERPRISEEVAL_OEMRET_x64FRE_en-us.iso",
		"win11-marbello-golden.qcow2",
		"ubuntu-24.04-desktop.iso",
		"readme.txt",
		"image.tar.gz",
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte{}, 0644); err != nil {
			t.Fatal(err)
		}
	}

	images, err := Scan(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(images) != 6 {
		t.Fatalf("expected 6 images, got %d: %+v", len(images), images)
	}

	expected := map[string]string{
		"Rocky-10-GenericCloud-Base.latest.x86_64.qcow2": "rocky10",
		"noble-server-cloudimg-amd64.img":                "ubuntu24.04",
		"debian-12-generic-amd64.qcow2":                  "debian12",
		"Win10_22H2_English_x64v1.iso":                   "win10",
		"26300.9457.260913-1737.26h2_ge_release_svc_refresh_CLIENTENTERPRISEEVAL_OEMRET_x64FRE_en-us.iso": "win11",
		"win11-marbello-golden.qcow2": "win11",
	}
	provisioners := map[string]Provisioner{}
	for _, img := range images {
		want, ok := expected[img.Filename]
		if !ok {
			t.Errorf("unexpected image: %s", img.Filename)
			continue
		}
		if img.OS.OSVariant != want {
			t.Errorf("%s: got %q, want %q", img.Filename, img.OS.OSVariant, want)
		}
		provisioners[img.Filename] = img.OS.Provisioner
	}
	if provisioners["Win10_22H2_English_x64v1.iso"] != ProvisionerWindowsUnattend {
		t.Errorf("Windows ISO provisioner = %q", provisioners["Win10_22H2_English_x64v1.iso"])
	}
	if provisioners["win11-marbello-golden.qcow2"] != ProvisionerWindowsImage {
		t.Errorf("Windows golden image provisioner = %q", provisioners["win11-marbello-golden.qcow2"])
	}
}

func TestScan_NotFound(t *testing.T) {
	_, err := Scan("/nonexistent/path")
	if err == nil {
		t.Fatal("expected error for nonexistent path")
	}
}
