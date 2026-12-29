package hypervisor

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DiskSpec is one virt-install --disk argument.
type DiskSpec struct {
	Path   string
	Format string // defaults to qcow2 for disks
	Bus    string // defaults to virtio
	Device string // defaults to disk; use cdrom for seed media
}

func (d DiskSpec) arg() string {
	device := d.Device
	if device == "" {
		device = "disk"
	}
	parts := []string{"path=" + d.Path}
	if device == "cdrom" {
		return strings.Join(append(parts, "device=cdrom"), ",")
	}
	format := d.Format
	if format == "" {
		format = "qcow2"
	}
	bus := d.Bus
	if bus == "" {
		bus = "virtio"
	}
	return strings.Join(append(parts, "format="+format, "bus="+bus), ",")
}

// NICSpec is one virt-install --network argument.
type NICSpec struct {
	Network string
	MAC     string
	Model   string
}

func (n NICSpec) arg() string {
	parts := []string{"network=" + n.Network}
	if n.MAC != "" {
		parts = append(parts, "mac="+n.MAC)
	}
	model := n.Model
	if model == "" {
		model = "virtio"
	}
	parts = append(parts, "model="+model)
	return strings.Join(parts, ",")
}

// FilesystemSpec describes a virtiofs host-directory mount.
type FilesystemSpec struct {
	SourceDir string
	Tag       string
}

func (f FilesystemSpec) arg() string {
	tag := f.Tag
	if tag == "" {
		tag = "marbello"
	}
	return fmt.Sprintf("type=mount,driver.type=virtiofs,source.dir=%s,target.dir=%s", f.SourceDir, tag)
}

type VMConfig struct {
	Name        string
	RAM         string
	CPUs        string
	Disks       []DiskSpec
	NICs        []NICSpec
	SharedMem   bool
	Filesystems []FilesystemSpec
	OSVariant   string
	Machine     string
	UEFI        bool
	SecureBoot  bool
	UEFILoader  string
	UEFIVars    string
	SMM         bool
	TPMVersion  string
	Graphics    string
	Video       string
	BootOrder   []string
	NoImport    bool
	NoSerial    bool
}

// VirtInstallArgs builds the exact virt-install argv for a VM config.
func VirtInstallArgs(cfg *VMConfig) []string {
	args := []string{
		"virt-install",
		"--name", cfg.Name,
		"--memory", cfg.RAM,
		"--vcpus", cfg.CPUs,
	}
	for _, disk := range cfg.Disks {
		args = append(args, "--disk", disk.arg())
	}
	for _, nic := range cfg.NICs {
		args = append(args, "--network", nic.arg())
	}
	if cfg.SharedMem || len(cfg.Filesystems) > 0 {
		args = append(args, "--memorybacking", "source.type=memfd,access.mode=shared")
	}
	for _, fs := range cfg.Filesystems {
		args = append(args, "--filesystem", fs.arg())
	}
	args = append(args, "--os-variant", cfg.OSVariant)
	if cfg.Machine != "" {
		args = append(args, "--machine", cfg.Machine)
	}
	bootOpts := []string{}
	if cfg.UEFILoader != "" {
		// Explicit OVMF loader avoids libvirt firmware-descriptor lookup when
		// domcapabilities does not advertise Secure Boot.
		bootOpts = append(bootOpts,
			"loader="+cfg.UEFILoader,
			"loader.readonly=yes",
			"loader.type=pflash",
		)
		if cfg.SecureBoot {
			bootOpts = append(bootOpts, "loader.secure=yes")
		}
		if cfg.UEFIVars != "" {
			bootOpts = append(bootOpts, "nvram.template="+cfg.UEFIVars)
		}
		for i, dev := range cfg.BootOrder {
			bootOpts = append(bootOpts, fmt.Sprintf("boot%d.dev=%s", i, dev))
		}
	} else {
		if cfg.UEFI || cfg.SecureBoot {
			bootOpts = append(bootOpts, "uefi")
		}
		if cfg.SecureBoot {
			bootOpts = append(bootOpts,
				"firmware.feature0.name=secure-boot",
				"firmware.feature0.enabled=yes",
				"firmware.feature1.name=enrolled-keys",
				"firmware.feature1.enabled=yes",
			)
		}
		bootOpts = append(bootOpts, cfg.BootOrder...)
	}
	if len(bootOpts) > 0 {
		args = append(args, "--boot", strings.Join(bootOpts, ","))
	}
	if cfg.SMM {
		args = append(args, "--features", "smm.state=on")
	}
	if cfg.TPMVersion != "" {
		args = append(args, "--tpm", "backend.type=emulator,backend.version="+cfg.TPMVersion)
	}
	graphics := cfg.Graphics
	if graphics == "" {
		graphics = "vnc,listen=127.0.0.1"
	}
	args = append(args, "--graphics", graphics)
	if cfg.Video != "" {
		args = append(args, "--video", cfg.Video)
	}
	if !cfg.NoSerial {
		args = append(args, "--console", "pty,target_type=serial")
	}
	if !cfg.NoImport {
		args = append(args, "--import")
	}
	args = append(args, "--noautoconsole")
	return args
}

func Deploy(cfg *VMConfig, useSudo bool) error {
	args := VirtInstallArgs(cfg)

	cmd := exec.Command("sudo", args...)
	if !useSudo {
		cmd = exec.Command(args[0], args[1:]...)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("virt-install failed: %w\n%s", err, out)
	}
	return nil
}

func Destroy(name string, useSudo bool) error {
	prefix := []string{}
	if useSudo {
		prefix = []string{"sudo"}
	}

	// Stopping an already-stopped domain is expected to fail; continue to
	// undefine it. The undefine result is reported if the VM remains.
	virshArgs := append(prefix, "virsh", "destroy", name)
	_ = exec.Command(virshArgs[0], virshArgs[1:]...).Run()

	// Never use --remove-all-storage: it deletes attached installation ISOs
	// and base images from the shared image library. Callers remove only the
	// VM's own disks/seed explicitly.
	undefineArgs := append(prefix, "virsh", "undefine", name)
	if domainHasNVRAM(name, prefix) {
		// Secure Boot/TPM VMs with managed NVRAM require --nvram to undefine.
		undefineArgs = append(undefineArgs, "--nvram")
	}
	out, err := exec.Command(undefineArgs[0], undefineArgs[1:]...).CombinedOutput()
	if err != nil && VMExists(name, useSudo) {
		return fmt.Errorf("virsh undefine: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type VMEntry struct {
	ID    string
	Name  string
	State string
}

func List(useSudo bool) ([]VMEntry, error) {
	args := []string{"virsh", "list", "--all"}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return nil, fmt.Errorf("virsh list: %w", err)
	}
	var entries []VMEntry
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		if line == "" || strings.HasPrefix(line, "---") || strings.HasPrefix(line, " Id") {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			entries = append(entries, VMEntry{
				ID:    fields[0],
				Name:  fields[1],
				State: strings.Join(fields[2:], " "),
			})
		}
	}
	return entries, nil
}

func VMStart(name string, useSudo bool) error {
	args := []string{"virsh", "start", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("virsh start: %w\n%s", err, out)
	}
	return nil
}

func VMShutdown(name string, useSudo bool) error {
	args := []string{"virsh", "shutdown", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("virsh shutdown: %w\n%s", err, out)
	}
	return nil
}

func VMStop(name string, useSudo bool) error {
	args := []string{"virsh", "destroy", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("virsh destroy: %w\n%s", err, out)
	}
	return nil
}

func VMReboot(name string, useSudo bool) error {
	args := []string{"virsh", "reboot", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("virsh reboot: %w\n%s", err, out)
	}
	return nil
}

func VMConsole(name string, useSudo bool) error {
	args := []string{"virsh", "console", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("virsh console: %w", err)
	}
	return nil
}

// domainHasNVRAM reports whether a domain has a managed NVRAM/varstore file.
func domainHasNVRAM(name string, prefix []string) bool {
	args := append(append([]string{}, prefix...), "virsh", "dumpxml", name)
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "<nvram")
}

// SendKey injects a key press into a running domain via virsh send-key.
func SendKey(name, key string, useSudo bool) error {
	args := []string{"virsh", "send-key", name, "--holdtime", "100", key}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("virsh send-key: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// PressWindowsBootKey nudges Windows installation media past the
// "Press any key to boot from CD or DVD" prompt during unattended boots.
func PressWindowsBootKey(name string, useSudo bool) {
	time.Sleep(2 * time.Second)
	for i := 0; i < 10; i++ {
		_ = SendKey(name, "KEY_SPACE", useSudo)
		time.Sleep(time.Second)
	}
}

// DomainHasSpice reports whether a VM's XML defines SPICE graphics.
func DomainHasSpice(name string, useSudo bool) bool {
	args := []string{"dumpxml", name}
	if useSudo {
		args = append([]string{"sudo"}, append([]string{"virsh"}, args...)...)
	} else {
		args = append([]string{"virsh"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "<graphics type='spice'") ||
		strings.Contains(string(out), `<graphics type="spice"`)
}

// VMView opens the guest graphical display with virt-viewer.
func VMView(name string, useSudo bool, sharedDir string) error {
	args := []string{"virt-viewer", "--connect", "qemu:///system"}
	if sharedDir != "" && DomainHasSpice(name, useSudo) {
		args = append(args, "--spice-shared-dir="+sharedDir)
	}
	args = append(args, name)
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("virt-viewer: %w", err)
	}
	return nil
}

func VMEdit(name string, useSudo bool) error {
	args := []string{"virsh", "edit", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("virsh edit: %w", err)
	}
	return nil
}

func VMExists(name string, useSudo bool) bool {
	args := []string{"virsh", "dominfo", name}
	cmd := exec.Command(args[0], args[1:]...)
	if useSudo {
		cmd = exec.Command("sudo", args...)
	}
	return cmd.Run() == nil
}

func GetMAC(name string, useSudo bool) (string, error) {
	args := []string{"virsh", "dumpxml", name}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return "", fmt.Errorf("dumpxml: %w", err)
	}
	return extractMAC(string(out)), nil
}

func GetDHCPLease(network string, mac string, useSudo bool) (string, error) {
	args := []string{"virsh", "net-dhcp-leases", network}
	if useSudo {
		args = append([]string{"sudo"}, args...)
	}
	out, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return "", fmt.Errorf("net-dhcp-leases: %w", err)
	}
	return extractIP(string(out), mac), nil
}
