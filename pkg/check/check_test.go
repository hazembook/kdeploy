package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKVM(t *testing.T) {
	r := KVM()
	t.Logf("KVM: passed=%v err=%q", r.Passed, r.Error)
}

func TestSSHKey(t *testing.T) {
	path, r := SSHKey()
	t.Logf("SSHKey: passed=%v path=%q err=%q", r.Passed, path, r.Error)
}

func TestDiskSpace(t *testing.T) {
	dir := t.TempDir()
	r := DiskSpace(dir, 1024)
	if !r.Passed {
		t.Errorf("expected disk check to pass in temp dir: %s", r.Error)
	}
}

func TestDiskSpace_NoSpace(t *testing.T) {
	r := DiskSpace("/nonexistent", 1024)
	if r.Passed {
		t.Fatal("expected failure for nonexistent path")
	}
}

func TestEnsureSSHKey(t *testing.T) {
	home := t.TempDir()
	oldHome := os.Getenv("HOME")
	os.Setenv("HOME", home)
	defer os.Setenv("HOME", oldHome)

	keyPath, err := EnsureSSHKey()
	if err != nil {
		t.Fatalf("EnsureSSHKey: %v", err)
	}
	if !strings.Contains(keyPath, "id_ed25519") {
		t.Errorf("expected ed25519 key, got %q", keyPath)
	}
	if _, err := os.Stat(keyPath + ".pub"); err != nil {
		t.Errorf("public key not found: %v", err)
	}
}

func TestDetectDistro(t *testing.T) {
	distro := DetectDistro()
	if distro == "" {
		t.Fatal("expected non-empty distro")
	}
	t.Logf("Detected distro: %s", distro)
}

func TestDistroPackageList(t *testing.T) {
	for _, d := range []string{"arch", "debian", "ubuntu", "fedora", "rocky", "opensuse"} {
		pkgs := DistroPackageList(d)
		if pkgs == "" {
			t.Errorf("expected packages for distro %q", d)
		}
	}
	if pkgs := DistroPackageList("unknown"); pkgs != "" {
		t.Errorf("expected empty for unknown distro, got %q", pkgs)
	}
}

func TestFindOVMF(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "OVMF_CODE.fd")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := findOVMF([]string{filepath.Join(dir, "missing"), path}); !ok || got != path {
		t.Errorf("findOVMF = %q, %v", got, ok)
	}
	if _, ok := findOVMF([]string{filepath.Join(dir, "missing")}); ok {
		t.Error("findOVMF found a missing file")
	}
}

func TestWindowsPackageList(t *testing.T) {
	for _, d := range []string{"arch", "debian", "ubuntu", "fedora", "rocky", "opensuse"} {
		pkgs := WindowsPackageList(d)
		if pkgs == "" {
			t.Errorf("expected Windows packages for distro %q", d)
		}
		for _, want := range []string{"swtpm"} {
			if !strings.Contains(pkgs, want) {
				t.Errorf("Windows package list for %s missing %q: %s", d, want, pkgs)
			}
		}
	}
	if got := WindowsPackageList("unknown"); got != "" {
		t.Errorf("unknown distro packages = %q", got)
	}
}

func TestRequiredWindowsTools(t *testing.T) {
	results := RequiredWindowsTools()
	names := map[string]bool{}
	for _, r := range results {
		names[r.Name] = true
	}
	for _, want := range []string{"virsh", "virt-install", "qemu-img", "swtpm", "ISO tool", "OVMF firmware", "Dependencies"} {
		if !names[want] {
			t.Errorf("RequiredWindowsTools missing %q: %+v", want, results)
		}
	}
}

func TestRequiredWindowsImageTools(t *testing.T) {
	results := RequiredWindowsImageTools()
	names := map[string]bool{}
	for _, r := range results {
		names[r.Name] = true
	}
	for _, want := range []string{"virsh", "virt-install", "qemu-img", "swtpm", "OVMF firmware", "Dependencies"} {
		if !names[want] {
			t.Errorf("RequiredWindowsImageTools missing %q: %+v", want, results)
		}
	}
	if names["ISO tool"] {
		t.Error("prepared image tools should not require an ISO creation tool")
	}
}

func TestSecureBootEnumYes(t *testing.T) {
	if secureBootEnumYes("<firmwareFeatures><enum name='secureBoot'><value>no</value></enum></firmwareFeatures>") {
		t.Error("secureBoot=no parsed as yes")
	}
	if !secureBootEnumYes("<firmwareFeatures><enum name='secureBoot'><value>yes</value></enum></firmwareFeatures>") {
		t.Error("secureBoot=yes parsed as no")
	}
}

func TestFindSecureBootFirmware(t *testing.T) {
	loader, vars, ok := FindSecureBootFirmware()
	if !ok {
		t.Skip("OVMF Secure Boot files not installed on this host")
	}
	if loader == "" || vars == "" {
		t.Errorf("empty Secure Boot firmware paths: %q %q", loader, vars)
	}
}

func TestRequiredTools(t *testing.T) {
	results := RequiredTools()
	// We expect at least some tools to exist on the test system
	found := false
	for _, r := range results {
		if r.Passed {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected at least one tool to be found")
	}
}

func TestIsNetActive(t *testing.T) {
	tests := []struct {
		input  string
		expect bool
	}{
		{"Active:          yes", true},
		{"Active:          no", false},
		{"  Name: default\nActive:          yes", true},
		{"  Name: default\nState: inactive", false},
	}
	for _, tt := range tests {
		if got := isNetActive(tt.input); got != tt.expect {
			t.Errorf("isNetActive(%q) = %v, want %v", tt.input, got, tt.expect)
		}
	}
}

func TestAll(t *testing.T) {
	dir := t.TempDir()
	results := All(dir, 1024)
	if len(results) == 0 {
		t.Fatal("expected at least one check")
	}
}

func TestLibvirt(t *testing.T) {
	r := Libvirt()
	t.Logf("Libvirt: passed=%v err=%q", r.Passed, r.Error)
}

func TestUFWBridgeRule(t *testing.T) {
	rules := "Anywhere on virbr-test ALLOW FWD Anywhere on virbr-test\n"
	if !ufwBridgeRule(rules, "virbr-test") {
		t.Fatal("expected the bridge rule to match")
	}
	related := "Anywhere on virbr-test-lab ALLOW FWD Anywhere on virbr-test-lab\n"
	if ufwBridgeRule(related, "virbr-test") {
		t.Fatal("virbr-test must not match virbr-test-lab")
	}
	if ufwBridgeRule("", "virbr-test") {
		t.Fatal("empty rules must not match")
	}
}

func TestRemoveFirewallRule(t *testing.T) {
	dir := t.TempDir()
	rules := filepath.Join(dir, "ufw-rules")
	writeFake := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
	}
	writeFake("sudo", `#!/bin/sh
if [ "${1:-}" = "ufw" ]; then
  shift
  exec ufw "$@"
fi
echo "unexpected sudo: $*" >&2
exit 99
`)
	writeFake("ufw", `#!/bin/sh
case "$*" in
  status)
    echo "Status: active"
    if [ -f "$UFW_RULES" ]; then cat "$UFW_RULES"; fi
    ;;
  "route delete allow in on $UFW_BRIDGE") rm -f "$UFW_RULES" ;;
  *) echo "unexpected ufw: $*" >&2; exit 1 ;;
esac
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("UFW_RULES", rules)
	t.Setenv("UFW_BRIDGE", "virbr-test")

	if err := os.WriteFile(rules, []byte("Anywhere on virbr-test ALLOW FWD Anywhere on virbr-test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveFirewallRule("virbr-test", false)
	if err != nil {
		t.Fatalf("RemoveFirewallRule: %v", err)
	}
	if !removed {
		t.Fatal("expected the rule to be removed")
	}
	if _, err := os.Stat(rules); !os.IsNotExist(err) {
		t.Fatalf("rules file still exists: %v", err)
	}

	removed, err = RemoveFirewallRule("virbr-test", false)
	if err != nil {
		t.Fatalf("second RemoveFirewallRule: %v", err)
	}
	if removed {
		t.Fatal("expected a no-op when the rule is already gone")
	}

	if err := os.WriteFile(rules, []byte("Anywhere on virbr-test-lab ALLOW FWD Anywhere on virbr-test-lab\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err = RemoveFirewallRule("virbr-test", false)
	if err != nil {
		t.Fatalf("related-bridge RemoveFirewallRule: %v", err)
	}
	if removed {
		t.Fatal("a related bridge name must not be removed")
	}
}
