package detect

import "testing"

func TestDetectOS(t *testing.T) {
	tests := []struct {
		filename string
		want     string
	}{
		{"Rocky-10-GenericCloud-Base.latest.x86_64.qcow2", "rocky10"},
		{"Rocky-9-GenericCloud-Base.latest.x86_64.qcow2", "rocky9"},
		{"noble-server-cloudimg-amd64.img", "ubuntu24.04"},
		{"jammy-server-cloudimg-amd64.img", "ubuntu22.04"},
		{"debian-12-generic-amd64.qcow2", "debian12"},
		{"generic_alpine-3.23.3-x86_64-bios-cloudinit-r0.qcow2", "alpinelinux3.23"},
		{"Fedora-Cloud-Base-41-1.4.x86_64.qcow2", "fedora41"},
		{"unknown-image.qcow2", "generic"},
		{"Win10_22H2_English_x64v1.iso", "win10"},
		{"en-us_windows_10_consumer_editions_version_22h2_x64_dvd.iso", "win10"},
		{"WIN11_26H2_English_x64.iso", "win11"},
		{"26300.9457.260913-1737.26h2_ge_release_svc_refresh_CLIENTENTERPRISEEVAL_OEMRET_x64FRE_en-us.iso", "win11"},
		{"windows-11-enterprise-eval.iso", "win11"},
		{"Win7_Ultimate_SP1_x64.iso", "win7"},
	}
	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			got := DetectOS(tt.filename)
			if got.OSVariant != tt.want {
				t.Errorf("DetectOS(%q) = %q, want %q", tt.filename, got.OSVariant, tt.want)
			}
		})
	}
}

func TestDetectOSWindowsProvisioner(t *testing.T) {
	for _, name := range []string{"Win10_22H2.iso", "Win11_26H2.iso", "Win7_SP1.iso"} {
		info := DetectOS(name)
		if !info.IsWindows() || info.Provisioner != ProvisionerWindowsUnattend || info.Distro != "windows" {
			t.Errorf("DetectOS(%q) = %+v, want windows unattended", name, info)
		}
	}
	linux := DetectOS("Rocky-10.qcow2")
	if linux.IsWindows() || linux.Provisioner != ProvisionerCloudInit {
		t.Errorf("Linux image classified as %+v", linux)
	}
}
