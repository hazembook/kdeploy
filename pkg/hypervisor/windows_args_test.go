package hypervisor

import (
	"strings"
	"testing"
)

func argValue(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestVirtInstallArgsLinuxUnchanged(t *testing.T) {
	args := VirtInstallArgs(&VMConfig{
		Name:      "demo",
		RAM:       "2048",
		CPUs:      "2",
		Disks:     []DiskSpec{{Path: "/tmp/demo.qcow2"}, {Path: "/tmp/seed.iso", Device: "cdrom"}},
		NICs:      []NICSpec{{Network: "default"}},
		OSVariant: "rocky9",
	})
	if !hasArg(args, "--import") {
		t.Error("Linux args lost --import")
	}
	if !hasArg(args, "--console") {
		t.Error("Linux args lost --console")
	}
	if argValue(args, "--graphics") != "vnc,listen=127.0.0.1" {
		t.Errorf("graphics = %q", argValue(args, "--graphics"))
	}
	if argValue(args, "--os-variant") != "rocky9" {
		t.Errorf("os-variant = %q", argValue(args, "--os-variant"))
	}
}

func TestVirtInstallArgsVirtiofs(t *testing.T) {
	args := VirtInstallArgs(&VMConfig{
		Name:        "win11",
		RAM:         "4096",
		CPUs:        "2",
		OSVariant:   "win11",
		SharedMem:   true,
		Filesystems: []FilesystemSpec{{SourceDir: "/home/hazem/vm-share", Tag: "marbello"}},
		NoImport:    true,
	})
	if got := argValue(args, "--memorybacking"); got != "source.type=memfd,access.mode=shared" {
		t.Errorf("memorybacking = %q", got)
	}
	if got := argValue(args, "--filesystem"); got != "type=mount,driver.type=virtiofs,source.dir=/home/hazem/vm-share,target.dir=marbello" {
		t.Errorf("filesystem = %q", got)
	}
}

func TestVirtInstallArgsWindows11(t *testing.T) {
	args := VirtInstallArgs(&VMConfig{
		Name:       "win11",
		RAM:        "4096",
		CPUs:       "2",
		Disks:      []DiskSpec{{Path: "/tmp/win.qcow2", Bus: "sata"}, {Path: "/tmp/Win11.iso", Device: "cdrom"}},
		NICs:       []NICSpec{{Network: "default", Model: "e1000e"}},
		OSVariant:  "win11",
		Machine:    "q35",
		UEFI:       true,
		SecureBoot: true,
		TPMVersion: "2.0",
		BootOrder:  []string{"hd", "cdrom"},
		NoImport:   true,
		NoSerial:   true,
	})
	boot := argValue(args, "--boot")
	for _, want := range []string{"uefi", "firmware.feature0.name=secure-boot", "firmware.feature0.enabled=yes", "firmware.feature1.name=enrolled-keys", "hd", "cdrom"} {
		if !strings.Contains(boot, want) {
			t.Errorf("boot = %q, missing %q", boot, want)
		}
	}
	if argValue(args, "--tpm") != "backend.type=emulator,backend.version=2.0" {
		t.Errorf("tpm = %q", argValue(args, "--tpm"))
	}
	if argValue(args, "--machine") != "q35" {
		t.Errorf("machine = %q", argValue(args, "--machine"))
	}
	if hasArg(args, "--import") {
		t.Error("Windows ISO install must not pass --import")
	}
	if hasArg(args, "--console") {
		t.Error("Windows install should not require a serial console")
	}
}

func TestVirtInstallArgsWindows11ExplicitFirmware(t *testing.T) {
	args := VirtInstallArgs(&VMConfig{
		Name:       "win11",
		RAM:        "4096",
		CPUs:       "2",
		OSVariant:  "win11",
		Machine:    "q35",
		UEFI:       true,
		SecureBoot: true,
		UEFILoader: "/usr/share/edk2/x64/OVMF_CODE.secboot.4m.fd",
		UEFIVars:   "/usr/share/edk2/x64/OVMF_VARS.4m.fd",
		SMM:        true,
		TPMVersion: "2.0",
		BootOrder:  []string{"hd", "cdrom"},
		NoImport:   true,
		NoSerial:   true,
	})
	boot := argValue(args, "--boot")
	for _, want := range []string{
		"loader=/usr/share/edk2/x64/OVMF_CODE.secboot.4m.fd",
		"loader.readonly=yes",
		"loader.secure=yes",
		"nvram.template=/usr/share/edk2/x64/OVMF_VARS.4m.fd",
		"boot0.dev=hd",
		"boot1.dev=cdrom",
	} {
		if !strings.Contains(boot, want) {
			t.Errorf("boot = %q, missing %q", boot, want)
		}
	}
	if strings.Contains(boot, "uefi") {
		t.Errorf("explicit loader should not use automatic uefi selection: %q", boot)
	}
	if argValue(args, "--features") != "smm.state=on" {
		t.Errorf("features = %q", argValue(args, "--features"))
	}
}

func TestVirtInstallArgsWindows7(t *testing.T) {
	args := VirtInstallArgs(&VMConfig{
		Name:      "win7",
		RAM:       "2048",
		CPUs:      "2",
		OSVariant: "win7",
		BootOrder: []string{"hd", "cdrom"},
		NoImport:  true,
		NoSerial:  true,
	})
	if argValue(args, "--boot") != "hd,cdrom" {
		t.Errorf("boot = %q", argValue(args, "--boot"))
	}
	if hasArg(args, "--tpm") {
		t.Error("Windows 7 should not configure TPM")
	}
	if strings.Contains(argValue(args, "--boot"), "uefi") {
		t.Errorf("Windows 7 boot = %q", argValue(args, "--boot"))
	}
}
