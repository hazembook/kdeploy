package check

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hazembook/kdeploy/pkg/storage"
)

type Result struct {
	Name   string
	Passed bool
	Error  string
}

func KVM() Result {
	if _, err := os.Stat("/dev/kvm"); err == nil {
		return Result{Name: "KVM device", Passed: true}
	}
	out, err := exec.Command("lsmod").Output()
	if err == nil && strings.Contains(string(out), "kvm") {
		return Result{Name: "KVM module", Passed: true}
	}
	return Result{Name: "KVM", Passed: false, Error: "KVM not available (enable in BIOS or load kvm module)"}
}

func Libvirt() Result {
	err := exec.Command("virsh", "list").Run()
	if err == nil {
		return Result{Name: "Libvirt", Passed: true}
	}
	err = exec.Command("sudo", "virsh", "list").Run()
	if err == nil {
		return Result{Name: "Libvirt (via sudo)", Passed: true}
	}
	return Result{Name: "Libvirt", Passed: false, Error: "libvirtd not running or not accessible"}
}

func DiskSpace(path string, minKB uint64) Result {
	info, err := storage.CheckSpace(path)
	if err != nil {
		return Result{Name: "Disk space", Passed: false, Error: err.Error()}
	}
	if info.AvailableKB < minKB {
		return Result{
			Name:   "Disk space",
			Passed: false,
			Error:  fmt.Sprintf("only %dMB available at %s, need %dMB", info.AvailableKB/1024, path, minKB/1024),
		}
	}
	return Result{Name: "Disk space", Passed: true}
}

func findSSHKey() (string, bool) {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".ssh", "id_rsa"),
		filepath.Join(home, ".ssh", "id_ecdsa"),
	}
	for _, key := range candidates {
		pub := key + ".pub"
		if _, err := os.Stat(pub); err == nil {
			return key, true
		}
	}
	return "", false
}

func SSHKey() (string, Result) {
	key, ok := findSSHKey()
	if ok {
		return key, Result{Name: "SSH key", Passed: true}
	}
	home, _ := os.UserHomeDir()
	return "", Result{Name: "SSH key", Passed: false, Error: fmt.Sprintf("no SSH key found in %s/.ssh/", home)}
}

func EnsureSSHKey() (string, error) {
	if key, ok := findSSHKey(); ok {
		return key, nil
	}
	home, _ := os.UserHomeDir()
	keyPath := filepath.Join(home, ".ssh", "id_ed25519")
	os.MkdirAll(filepath.Join(home, ".ssh"), 0700)
	cmd := exec.Command("ssh-keygen", "-t", "ed25519", "-f", keyPath, "-N", "")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ssh-keygen failed: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return keyPath, nil
}

func isNetActive(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Active:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Active:")) == "yes"
		}
	}
	return false
}

func DefaultNetwork(useSudo bool) Result {
	out, err := netInfoOut("default", useSudo)
	if err != nil {
		return Result{Name: "Default network", Passed: false, Error: "default network not defined"}
	}
	if !isNetActive(out) {
		return Result{Name: "Default network", Passed: false, Error: "default network exists but is not active"}
	}
	return Result{Name: "Default network", Passed: true}
}

func netInfoOut(netName string, useSudo bool) (string, error) {
	cmd := exec.Command("virsh", "net-info", netName)
	if useSudo {
		cmd = exec.Command("sudo", "virsh", "net-info", netName)
	}
	out, err := cmd.Output()
	return string(out), err
}

func EnsureDefaultNetwork(useSudo bool) error {
	virsh := func(args ...string) (string, error) {
		cmd := exec.Command("virsh", args...)
		if useSudo {
			cmd = exec.Command("sudo", append([]string{"virsh"}, args...)...)
		}
		out, err := cmd.Output()
		return string(out), err
	}

	_, err := virsh("net-info", "default")
	if err != nil {
		xmlPath := "/usr/share/libvirt/networks/default.xml"
		if _, statErr := os.Stat(xmlPath); statErr != nil {
			return fmt.Errorf("default network XML not found at %s", xmlPath)
		}
		defErr := exec.Command("sudo", "virsh", "net-define", xmlPath).Run()
		if !useSudo {
			defErr = exec.Command("virsh", "net-define", xmlPath).Run()
		}
		if defErr != nil {
			return fmt.Errorf("define default network: %w", defErr)
		}
	}

	out, _ := virsh("net-info", "default")
	if !isNetActive(out) {
		virsh("net-start", "default")
	}

	virsh("net-autostart", "default")
	return nil
}

// ufwStatus returns the ufw status report when ufw is installed and enabled.
// ufw is a host-wide firewall, so it always runs through sudo even when
// libvirt does not. `ufw route show` does not exist in ufw 0.36; the route
// rules are included in `ufw status`.
func ufwStatus() (string, bool) {
	if _, err := exec.LookPath("ufw"); err != nil {
		return "", false
	}
	out, err := exec.Command("sudo", "ufw", "status").Output()
	if err != nil || !strings.Contains(string(out), "Status: active") {
		return "", false
	}
	return string(out), true
}

// ufwBridgeRule reports whether the status report mentions this bridge as a
// whole token, so virbr-a does not match virbr-a-lab.
func ufwBridgeRule(status, bridge string) bool {
	pattern := `\bon\s+` + regexp.QuoteMeta(bridge) + `(?:\s|$)`
	return regexp.MustCompile(pattern).MatchString(status)
}

// EnsureFirewallRule allows inbound traffic on a libvirt bridge when ufw is
// active. It is idempotent and a no-op when ufw is absent or inactive.
func EnsureFirewallRule(bridge string, useSudo bool) error {
	if bridge == "" {
		return nil
	}
	status, active := ufwStatus()
	if !active || ufwBridgeRule(status, bridge) {
		return nil
	}

	cmd := exec.Command("sudo", "ufw", "route", "allow", "in", "on", bridge)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// RemoveFirewallRule removes the bridge rule added by EnsureFirewallRule. The
// bool reports whether a rule was actually removed. It is idempotent and a
// no-op when ufw is absent, inactive, or has no rule for the bridge.
func RemoveFirewallRule(bridge string, useSudo bool) (bool, error) {
	if bridge == "" {
		return false, nil
	}
	status, active := ufwStatus()
	if !active || !ufwBridgeRule(status, bridge) {
		return false, nil
	}

	out, err := exec.Command("sudo", "ufw", "route", "delete", "allow", "in", "on", bridge).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("ufw route delete on %s: %w: %s", bridge, err, strings.TrimSpace(string(out)))
	}
	return true, nil
}

var requiredTools = []struct {
	Name    string
	Command string
	Package string // hint for display
}{
	{"virsh", "virsh", "libvirt"},
	{"virt-install", "virt-install", "virt-install"},
	{"cloud-localds", "cloud-localds", "cloud-image-utils / cloud-utils"},
	{"qemu-img", "qemu-img", "qemu-utils / qemu-img"},
	{"openssl", "openssl", "openssl"},
	{"aria2c/wget/curl", "", "aria2c wget curl"},
}

func RequiredTools() []Result {
	var results []Result
	var missing []string

	for _, tool := range requiredTools {
		if tool.Command != "" {
			if _, err := exec.LookPath(tool.Command); err != nil {
				missing = append(missing, tool.Name)
				results = append(results, Result{
					Name: tool.Name, Passed: false,
					Error: fmt.Sprintf("%s not found (install %s)", tool.Command, tool.Package),
				})
			} else {
				results = append(results, Result{Name: tool.Name, Passed: true})
			}
		}
	}

	// aria2c/wget/curl: need at least one downloader (aria2c preferred)
	foundDownloader := false
	for _, name := range []string{"aria2c", "wget", "curl"} {
		if _, err := exec.LookPath(name); err == nil {
			foundDownloader = true
			break
		}
	}
	if foundDownloader {
		results = append(results, Result{Name: "aria2c/wget/curl", Passed: true})
	} else {
		missing = append(missing, "aria2c/wget/curl")
		results = append(results, Result{
			Name: "aria2c/wget/curl", Passed: false,
			Error: "neither aria2c, wget nor curl found (install one)",
		})
	}

	if len(missing) > 0 {
		results = append(results, Result{
			Name: "Dependencies", Passed: false,
			Error: fmt.Sprintf("missing: %s", strings.Join(missing, ", ")),
		})
	} else {
		results = append(results, Result{Name: "Dependencies", Passed: true})
	}

	return results
}

var ovmfCandidates = []string{
	"/usr/share/edk2/x64/OVMF_CODE.secboot.4m.fd",
	"/usr/share/edk2/x64/OVMF_CODE.4m.fd",
	"/usr/share/edk2/x64/OVMF_CODE.secboot.fd",
	"/usr/share/edk2/x64/OVMF_CODE.fd",
	"/usr/share/edk2/ovmf/OVMF_CODE.fd",
	"/usr/share/edk2-ovmf/x64/OVMF_CODE.fd",
	"/usr/share/ovmf/x64/OVMF_CODE.fd",
	"/usr/share/OVMF/OVMF_CODE.fd",
}

func findOVMF(paths []string) (string, bool) {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, true
		}
	}
	return "", false
}

// OVMF checks that UEFI firmware is installed for Windows guests.
func OVMF() Result {
	if path, ok := findOVMF(ovmfCandidates); ok {
		return Result{Name: "OVMF firmware", Passed: true, Error: path}
	}
	return Result{Name: "OVMF firmware", Passed: false, Error: "OVMF firmware not found (install edk2-ovmf or ovmf)"}
}

var secureBootLoaders = []string{
	"/usr/share/edk2/x64/OVMF_CODE.secboot.4m.fd",
	"/usr/share/edk2/x64/OVMF_CODE.secboot.fd",
	"/usr/share/OVMF/OVMF_CODE.secboot.fd",
}

var secureBootVarstores = []string{
	"/usr/share/edk2/x64/OVMF_VARS.4m.fd",
	"/usr/share/edk2/x64/OVMF_VARS.fd",
	"/usr/share/OVMF/OVMF_VARS.fd",
}

// FindSecureBootFirmware returns an explicit OVMF Secure Boot loader and
// matching varstore template when libvirt's firmware descriptor lookup is
// unavailable on the host.
func FindSecureBootFirmware() (string, string, bool) {
	loader, ok := findOVMF(secureBootLoaders)
	if !ok {
		return "", "", false
	}
	vars, ok := findOVMF(secureBootVarstores)
	if !ok {
		return "", "", false
	}
	return loader, vars, true
}

func secureBootEnumYes(capabilities string) bool {
	idx := strings.Index(capabilities, "<enum name='secureBoot'>")
	if idx < 0 {
		return false
	}
	tail := capabilities[idx:]
	end := strings.Index(tail, "</enum>")
	if end < 0 {
		return false
	}
	return strings.Contains(tail[:end], "<value>yes</value>")
}

// SecureBootAdvertised reports whether libvirt advertises a Secure Boot
// firmware descriptor for automatic selection.
func SecureBootAdvertised() bool {
	out, err := exec.Command("virsh", "domcapabilities").Output()
	if err != nil {
		out, err = exec.Command("sudo", "virsh", "domcapabilities").Output()
	}
	return err == nil && secureBootEnumYes(string(out))
}

// SecureBootFirmware checks that Windows 11 Secure Boot can be configured,
// either via libvirt firmware descriptors or explicit OVMF files.
func SecureBootFirmware() Result {
	if SecureBootAdvertised() {
		return Result{Name: "Secure Boot firmware", Passed: true}
	}
	if loader, _, ok := FindSecureBootFirmware(); ok {
		return Result{Name: "Secure Boot firmware", Passed: true, Error: loader}
	}
	return Result{Name: "Secure Boot firmware", Passed: false, Error: "no Secure Boot firmware descriptor or OVMF secboot files found"}
}

func isoCreationTool() string {
	for _, name := range []string{"xorriso", "genisoimage", "mkisofs"} {
		if _, err := exec.LookPath(name); err == nil {
			return name
		}
	}
	return ""
}

func requiredWindowsTools(requireISO bool) []Result {
	var results []Result
	var missing []string

	addTool := func(name, command, pkg string) {
		if _, err := exec.LookPath(command); err != nil {
			missing = append(missing, name)
			results = append(results, Result{
				Name: name, Passed: false,
				Error: fmt.Sprintf("%s not found (install %s)", command, pkg),
			})
			return
		}
		results = append(results, Result{Name: name, Passed: true})
	}

	addTool("virsh", "virsh", "libvirt")
	addTool("virt-install", "virt-install", "virt-install")
	addTool("qemu-img", "qemu-img", "qemu-utils / qemu-img")
	addTool("swtpm", "swtpm", "swtpm")
	if requireISO {
		if isoCreationTool() == "" {
			missing = append(missing, "ISO tool")
			results = append(results, Result{
				Name: "ISO tool", Passed: false,
				Error: "xorriso or genisoimage not found (install xorriso/cdrtools)",
			})
		} else {
			results = append(results, Result{Name: "ISO tool", Passed: true})
		}
	}
	ovmf := OVMF()
	if ovmf.Passed {
		results = append(results, Result{Name: "OVMF firmware", Passed: true})
	} else {
		missing = append(missing, "OVMF firmware")
		results = append(results, ovmf)
	}
	secureBoot := SecureBootFirmware()
	if secureBoot.Passed {
		results = append(results, Result{Name: "Secure Boot firmware", Passed: true})
	} else {
		missing = append(missing, "Secure Boot firmware")
		results = append(results, secureBoot)
	}

	if len(missing) > 0 {
		results = append(results, Result{
			Name: "Dependencies", Passed: false,
			Error: fmt.Sprintf("missing: %s", strings.Join(missing, ", ")),
		})
	} else {
		results = append(results, Result{Name: "Dependencies", Passed: true})
	}
	return results
}

// RequiredWindowsTools checks the tools needed for unattended Windows
// ISO-based deployments. Linux cloud-init tools are intentionally not
// required here.
func RequiredWindowsTools() []Result {
	return requiredWindowsTools(true)
}

// RequiredWindowsImageTools checks tools for prepared Windows golden images;
// ISO authoring tools are not required.
func RequiredWindowsImageTools() []Result {
	return requiredWindowsTools(false)
}

func DetectDistro() string {
	osRelease, err := os.ReadFile("/etc/os-release")
	if err != nil {
		// Fallback checks
		if _, err := os.Stat("/etc/arch-release"); err == nil {
			return "arch"
		}
		if _, err := os.Stat("/etc/debian_version"); err == nil {
			return "debian"
		}
		if _, err := os.Stat("/etc/fedora-release"); err == nil {
			return "fedora"
		}
		return "unknown"
	}

	id := ""
	idLike := ""
	for _, line := range strings.Split(string(osRelease), "\n") {
		if strings.HasPrefix(line, "ID=") {
			id = strings.Trim(strings.TrimPrefix(line, "ID="), "\"'")
		}
		if strings.HasPrefix(line, "ID_LIKE=") {
			idLike = strings.Trim(strings.TrimPrefix(line, "ID_LIKE="), "\"'")
		}
	}

	distros := []string{id, idLike}
	for _, d := range distros {
		switch d {
		case "arch", "manjaro", "endeavouros", "cachyos":
			return "arch"
		case "ubuntu", "linuxmint", "pop":
			return "ubuntu"
		case "debian":
			return "debian"
		case "fedora", "rhel", "centos":
			return "fedora"
		case "rocky", "almalinux":
			return "rocky"
		}
		if strings.Contains(d, "opensuse") {
			return "opensuse"
		}
	}
	return id
}

func PackageManager(distro string) string {
	switch distro {
	case "arch":
		if _, err := exec.LookPath("pacman"); err == nil {
			return "pacman -S"
		}
	case "ubuntu", "debian":
		if _, err := exec.LookPath("apt"); err == nil {
			return "apt install"
		}
	case "fedora", "rocky":
		if _, err := exec.LookPath("dnf"); err == nil {
			return "dnf install"
		}
	}
	// Direct lookup by binary
	if _, err := exec.LookPath("pacman"); err == nil {
		return "pacman -S"
	}
	if _, err := exec.LookPath("apt"); err == nil {
		return "apt install"
	}
	if _, err := exec.LookPath("dnf"); err == nil {
		return "dnf install"
	}
	if _, err := exec.LookPath("yum"); err == nil {
		return "yum install"
	}
	if _, err := exec.LookPath("zypper"); err == nil {
		return "zypper install"
	}
	return "unknown"
}

var distroPackages = map[string]string{
	"arch":     "libvirt virt-install qemu-img cloud-utils openssl aria2c wget curl",
	"debian":   "libvirt-daemon-system virtinst qemu-utils cloud-image-utils openssl aria2c wget curl",
	"ubuntu":   "libvirt-daemon-system virtinst qemu-utils cloud-image-utils openssl aria2c wget curl",
	"fedora":   "libvirt virt-install qemu-img cloud-utils openssl aria2c wget curl",
	"rocky":    "libvirt virt-install qemu-img cloud-utils openssl aria2c wget curl",
	"opensuse": "libvirt virt-install qemu-tools cloud-utils openssl aria2c wget curl",
}

var windowsDistroPackages = map[string]string{
	"arch":     "libvirt virt-install qemu-img swtpm edk2-ovmf cdrtools",
	"debian":   "libvirt-daemon-system virtinst qemu-utils swtpm ovmf genisoimage",
	"ubuntu":   "libvirt-daemon-system virtinst qemu-utils swtpm ovmf genisoimage",
	"fedora":   "libvirt virt-install qemu-img swtpm edk2-ovmf genisoimage",
	"rocky":    "libvirt virt-install qemu-img swtpm edk2-ovmf genisoimage",
	"opensuse": "libvirt virt-install qemu-tools swtpm ovmf mkisofs",
}

func DistroPackageList(distro string) string {
	if pkgs, ok := distroPackages[distro]; ok {
		return pkgs
	}
	return ""
}

// WindowsPackageList returns the packages needed for Windows guest deploys.
func WindowsPackageList(distro string) string {
	if pkgs, ok := windowsDistroPackages[distro]; ok {
		return pkgs
	}
	return ""
}

func InstallDependencies(distro, pkgManager string) error {
	pkgs := DistroPackageList(distro)
	if pkgs == "" {
		return fmt.Errorf("no package list for distro %q", distro)
	}
	return InstallPackages(pkgs, pkgManager)
}

// InstallPackages installs an explicit package list with the detected package
// manager.
func InstallPackages(pkgs, pkgManager string) error {
	if !strings.Contains(pkgManager, " ") {
		return fmt.Errorf("unknown package manager format: %s", pkgManager)
	}

	parts := strings.SplitN(pkgManager, " ", 2)
	pkgMgr := parts[0]
	installArg := parts[1]

	var cmd *exec.Cmd
	switch pkgMgr {
	case "pacman":
		cmd = exec.Command("sudo", pkgMgr, "-S", "--needed")
		cmd.Args = append(cmd.Args, strings.Fields(pkgs)...)
	case "apt":
		cmd = exec.Command("sudo", "apt", "update")
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("apt update: %w", err)
		}
		cmd = exec.Command("sudo", pkgMgr, installArg, "-y")
		cmd.Args = append(cmd.Args, strings.Fields(pkgs)...)
	default:
		cmd = exec.Command("sudo", pkgMgr, installArg, "-y")
		cmd.Args = append(cmd.Args, strings.Fields(pkgs)...)
	}

	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("install failed: %w", err)
	}
	return nil
}

func All(path string, minDiskKB uint64) []Result {
	return []Result{
		KVM(),
		Libvirt(),
		DiskSpace(path, minDiskKB),
	}
}
