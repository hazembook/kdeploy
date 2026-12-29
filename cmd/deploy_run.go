package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/check"
	"github.com/hazembook/kdeploy/pkg/config"
	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/hazembook/kdeploy/pkg/iso"
	"github.com/hazembook/kdeploy/pkg/ssh"
	"github.com/hazembook/kdeploy/pkg/storage"
	"github.com/hazembook/kdeploy/pkg/windows"
)

func renderPreflightResults(u *ui.UI, results []check.Result) error {
	var failures []string
	for _, result := range results {
		if result.Passed {
			u.Success("%s", result.Name)
			continue
		}
		detail := result.Error
		if detail == "" {
			detail = "failed"
		}
		u.Failure("%s: %s", result.Name, detail)
		failures = append(failures, fmt.Sprintf("%s: %s", result.Name, detail))
	}
	if len(failures) > 0 {
		return fmt.Errorf("pre-flight check failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func networkPreflight(u *ui.UI, opts DeployOptions, cmdSudo bool) error {
	netResult := check.DefaultNetwork(cmdSudo)
	if netResult.Passed {
		u.Success("Default network active")
	} else {
		reason := netResult.Error
		if reason == "" {
			reason = "default network is not active"
		}
		u.Status("%s; starting it", reason)
		if err := check.EnsureDefaultNetwork(cmdSudo); err != nil {
			return fmt.Errorf("default network: %w", err)
		}
		u.Success("Default network ready")
	}

	for _, network := range opts.Networks {
		bridgeName := netName(network)
		if bridgeName == "default" {
			continue
		}
		u.Status("Configuring firewall for bridge %s", bridgeName)
		if err := check.EnsureFirewallRule(bridgeName, cmdSudo); err != nil {
			u.Warn("Firewall rule for bridge %s: %v", bridgeName, err)
		}
	}
	return nil
}

// deployPreflight runs the full KVM/libvirt/disk/network/SSH preflight used by
// deploy (unlike the tool-focused `check` command).
func deployPreflight(u *ui.UI, opts DeployOptions, minDiskKB uint64) (keyPath string, cmdSudo bool, err error) {
	cmdSudo = hypervisor.NeedsSudo()
	u.Section("Pre-flight checks")

	results := append(check.All(opts.StoragePath, minDiskKB), check.RequiredTools()...)
	if err := renderPreflightResults(u, results); err != nil {
		return "", cmdSudo, err
	}

	keyPath, err = check.EnsureSSHKey()
	if err != nil {
		return "", cmdSudo, fmt.Errorf("ssh key: %w", err)
	}
	u.Success("SSH key (%s)", keyPath)

	if err := networkPreflight(u, opts, cmdSudo); err != nil {
		return "", cmdSudo, err
	}

	return keyPath, cmdSudo, nil
}

// windowsDeployPreflight skips cloud-init, OpenSSL and SSH key checks while
// requiring the tools for Windows ISO installs or prepared golden images.
func windowsDeployPreflight(u *ui.UI, opts DeployOptions, image detect.ScannedImage, minDiskKB uint64) (cmdSudo bool, err error) {
	cmdSudo = hypervisor.NeedsSudo()
	u.Section("Windows pre-flight checks")

	windowsTools := check.RequiredWindowsTools()
	if image.OS.Provisioner == detect.ProvisionerWindowsImage {
		windowsTools = check.RequiredWindowsImageTools()
	}
	results := append(check.All(opts.StoragePath, minDiskKB), windowsTools...)
	if err := renderPreflightResults(u, results); err != nil {
		return cmdSudo, err
	}
	if err := networkPreflight(u, opts, cmdSudo); err != nil {
		return cmdSudo, err
	}
	return cmdSudo, nil
}

func removeExistingVM(u *ui.UI, name, storagePath string, cmdSudo bool) error {
	if !hypervisor.VMExists(name, cmdSudo) {
		return nil
	}
	u.Status("Replacing existing VM %q", name)
	if err := hypervisor.Destroy(name, cmdSudo); err != nil {
		return fmt.Errorf("replace existing VM: %w", err)
	}
	if hypervisor.VMExists(name, cmdSudo) {
		return fmt.Errorf("VM %q still exists after virsh undefine", name)
	}
	paths := append([]string{
		filepath.Join(storagePath, name+".qcow2"),
		filepath.Join(storagePath, name+"-seed.iso"),
	}, dataDiskPaths(storagePath, name)...)
	for _, path := range paths {
		if err := sudoRemove(path); err != nil {
			return err
		}
	}
	if includeDir, err := ssh.IncludeDir(); err == nil {
		if err := ssh.RemoveHostConfig(name, includeDir); err != nil {
			return err
		}
	}
	return nil
}

// configureWin11Firmware handles hosts where libvirt firmware descriptors do
// not advertise Secure Boot by selecting the explicit OVMF secboot loader and
// enabling SMM.
func configureWin11Firmware(vmCfg *hypervisor.VMConfig) error {
	if !vmCfg.SecureBoot {
		return nil
	}
	if check.SecureBootAdvertised() {
		return nil
	}
	loader, vars, ok := check.FindSecureBootFirmware()
	if !ok {
		return fmt.Errorf("Windows 11 Secure Boot firmware unavailable: install edk2-ovmf/ovmf or update libvirt firmware descriptors")
	}
	vmCfg.UEFILoader = loader
	vmCfg.UEFIVars = vars
	vmCfg.SMM = true
	return nil
}

// windowsVirtiofsMount returns the virtiofs configuration for Windows VMs when
// the configured host share directory exists. SMB remains a manual fallback.
// automationSSHPublicKey returns the host public key injected into Windows
// guests for passwordless admin SSH (QA automation only).
func automationSSHPublicKey() string {
	candidates := []string{os.Getenv("KDEPLOY_SSH_PUBKEY"), "~/.ssh/id_ed25519.pub"}
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		path := config.ExpandPath(candidate)
		data, err := os.ReadFile(path)
		if err == nil {
			if key := strings.TrimSpace(string(data)); key != "" {
				return key
			}
		}
	}
	return ""
}

func windowsVirtiofsMount(shareDir string) (bool, []hypervisor.FilesystemSpec) {
	if shareDir == "" {
		return false, nil
	}
	info, err := os.Stat(shareDir)
	if err != nil || !info.IsDir() {
		return false, nil
	}
	return true, []hypervisor.FilesystemSpec{{SourceDir: shareDir, Tag: "marbello"}}
}

// executeDeploy is the destructive half of deploy. It is called only after the
// interactive review (or directly with --yes).
func executeDeploy(ctx context.Context, u *ui.UI, opts DeployOptions, image detect.ScannedImage, keyPath string) error {
	if image.OS.IsWindows() {
		if image.OS.Provisioner == detect.ProvisionerWindowsImage {
			return executePreparedWindowsDeploy(ctx, u, opts, image)
		}
		return executeWindowsDeploy(ctx, u, opts, image)
	}
	cmdSudo := hypervisor.NeedsSudo()
	fileSudo := hypervisor.NeedsPrivilegedPath(opts.StoragePath)

	var cleanupFiles []string
	defer func() {
		for _, file := range cleanupFiles {
			sudoRemove(file)
		}
	}()

	if err := removeExistingVM(u, opts.Name, opts.StoragePath, cmdSudo); err != nil {
		return err
	}

	hash, err := iso.HashPassword(opts.Password)
	if err != nil {
		return fmt.Errorf("password hash: %w", err)
	}

	nics := buildNICs(opts)
	cloudData := &iso.CloudInitData{
		Hostname:     opts.Name,
		InstanceID:   fmt.Sprintf("%s-%d", opts.Name, time.Now().Unix()),
		SSHPublicKey: readPubKey(keyPath),
		PasswordHash: hash,
		Username:     os.Getenv("USER"),
		Packages:     opts.Packages,
		Interfaces:   deployInterfaces(nics, opts),
	}

	seedPath := filepath.Join(opts.StoragePath, opts.Name+"-seed.iso")
	cleanupFiles = append(cleanupFiles, seedPath)

	u.Section(fmt.Sprintf("Creating VM %q", opts.Name))
	if err := u.Spin(ctx, "Cloud-init seed", func(context.Context) error {
		return iso.GenerateSeedISO(cloudData, seedPath, fileSudo)
	}); err != nil {
		return fmt.Errorf("cloud-init iso: %w", err)
	}
	u.Success("Cloud-init seed")

	backingFmt, err := storage.DetectFormat(image.Path, fileSudo)
	if err != nil {
		return fmt.Errorf("detect backing format: %w", err)
	}

	overlayPath := filepath.Join(opts.StoragePath, opts.Name+".qcow2")
	cleanupFiles = append(cleanupFiles, overlayPath)
	if err := u.Spin(ctx, fmt.Sprintf("Disk overlay (%s)", opts.Size), func(context.Context) error {
		return storage.CreateOverlay(image.Path, overlayPath, opts.Size, backingFmt, fileSudo)
	}); err != nil {
		return fmt.Errorf("overlay: %w", err)
	}
	u.Success("Disk overlay (%s)", opts.Size)

	dataPaths := make([]string, 0, len(opts.ExtraDisks))
	for i, size := range opts.ExtraDisks {
		path := filepath.Join(opts.StoragePath, fmt.Sprintf("%s-data%d.qcow2", opts.Name, i+1))
		cleanupFiles = append(cleanupFiles, path)
		label := fmt.Sprintf("Data disk %d (%s)", i+1, size)
		if err := u.Spin(ctx, label, func(context.Context) error {
			return storage.CreateDataDisk(path, size, fileSudo)
		}); err != nil {
			return fmt.Errorf("data disk %d: %w", i+1, err)
		}
		u.Success("%s", label)
		dataPaths = append(dataPaths, path)
	}

	disks := []hypervisor.DiskSpec{{Path: overlayPath}}
	for _, path := range dataPaths {
		disks = append(disks, hypervisor.DiskSpec{Path: path})
	}
	disks = append(disks, hypervisor.DiskSpec{Path: seedPath, Device: "cdrom"})

	vmCfg := &hypervisor.VMConfig{
		Name:      opts.Name,
		RAM:       opts.RAM,
		CPUs:      opts.CPUs,
		Disks:     disks,
		NICs:      nics,
		OSVariant: image.OS.OSVariant,
	}
	if err := u.Spin(ctx, "VM defined and booted", func(context.Context) error {
		return hypervisor.Deploy(vmCfg, cmdSudo)
	}); err != nil {
		return fmt.Errorf("deploy: %w", err)
	}
	u.Success("VM defined and booted")

	var ip string
	primaryNetwork := netName(opts.Networks[0])
	if opts.IP != "" {
		ip = staticIPAddress(opts.IP)
		u.Success("IP address %s (static)", ip)
	} else if err := u.Spin(ctx, "IP address", func(context.Context) error {
		var err error
		ip, err = hypervisor.WaitForIP(opts.Name, primaryNetwork, cmdSudo, 90*time.Second)
		return err
	}); err != nil {
		return fmt.Errorf("ip discovery: %w\nTry `kdeploy console %s`, inspect `virsh net-dhcp-leases %s`, and check the host firewall", err, opts.Name, primaryNetwork)
	} else {
		u.Success("IP address %s", ip)
	}

	exec.Command("ssh-keygen", "-R", ip).Run()

	if err := u.Spin(ctx, "SSH ready", func(context.Context) error {
		return ssh.WaitForSSH(ip, 60*time.Second)
	}); err != nil {
		u.Warn("%v; try `kdeploy console %s`", err, opts.Name)
	} else {
		u.Success("SSH ready")
	}

	includeDir, err := ssh.IncludeDir()
	if err != nil {
		return fmt.Errorf("ssh include dir: %w", err)
	}
	if err := os.MkdirAll(includeDir, 0700); err != nil {
		return fmt.Errorf("ssh include dir: %w", err)
	}
	sshConfig := filepath.Join(os.Getenv("HOME"), ".ssh", "config")
	if err := ssh.EnsureInclude(sshConfig); err != nil {
		return fmt.Errorf("ssh config include: %w", err)
	}
	if err := ssh.WriteHostConfig(opts.Name, ip, os.Getenv("USER"), keyPath, includeDir); err != nil {
		return fmt.Errorf("ssh config: %w", err)
	}
	u.Success("SSH config written")

	cleanupFiles = nil

	u.Println("")
	u.Heading("VM ready")
	u.KV("Name", opts.Name, "IP", ip, "SSH", "ssh "+opts.Name)
	u.Println("        ssh " + opts.Name + "-root")
	u.Println("")
	u.Println("Next: kdeploy info " + opts.Name + " · kdeploy console " + opts.Name)
	return nil
}

func executeWindowsDeploy(ctx context.Context, u *ui.UI, opts DeployOptions, image detect.ScannedImage) error {
	version, err := windowsVersionForImage(image)
	if err != nil {
		return err
	}
	cfg, err := windows.NewConfig(version, opts.Name, opts.WindowsUser, opts.Password, opts.ProductKey)
	if err != nil {
		return err
	}
	answerXML, err := windows.RenderUnattend(cfg)
	if err != nil {
		return err
	}

	cmdSudo := hypervisor.NeedsSudo()
	fileSudo := hypervisor.NeedsPrivilegedPath(opts.StoragePath)

	if err := removeExistingVM(u, opts.Name, opts.StoragePath, cmdSudo); err != nil {
		return err
	}

	var cleanupFiles []string
	defer func() {
		for _, file := range cleanupFiles {
			sudoRemove(file)
		}
	}()

	u.Section(fmt.Sprintf("Creating Windows VM %q", opts.Name))
	var answerFiles []string
	shareCfg, err := config.Load(effectiveConfigPath())
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	shareDir := firstNonEmpty(opts.ShareDir, shareCfg.ShareDir)
	payloadDir := filepath.Join(shareDir, "payload")
	spiceMSIs, err := windows.EnsureSpiceMSIs("", []string{payloadDir}, nil)
	if err != nil {
		u.Warn("SPICE guest MSIs unavailable (%v); clipboard and shared folder will need manual installation", err)
	} else {
		scriptPath := filepath.Join(os.TempDir(), windows.SpiceInstallScriptName)
		if err := os.WriteFile(scriptPath, []byte(windows.SpiceInstallScript), 0o644); err != nil {
			return fmt.Errorf("write SPICE install script: %w", err)
		}
		defer os.Remove(scriptPath)
		answerFiles = append(answerFiles, spiceMSIs...)
		answerFiles = append(answerFiles, scriptPath)
	}
	virtioMSIs, err := windows.EnsureVirtiofsGuestTools("", []string{payloadDir}, nil)
	if err != nil {
		u.Warn("virtiofs guest tools unavailable (%v); native host drive install will need manual steps", err)
	} else {
		scriptPath := filepath.Join(os.TempDir(), windows.VirtiofsInstallScriptName)
		if err := os.WriteFile(scriptPath, []byte(windows.VirtiofsInstallScript), 0o644); err != nil {
			return fmt.Errorf("write virtiofs install script: %w", err)
		}
		defer os.Remove(scriptPath)
		answerFiles = append(answerFiles, virtioMSIs...)
		answerFiles = append(answerFiles, scriptPath)
	}
	if key := automationSSHPublicKey(); key != "" {
		sshMSIs, err := windows.EnsureOpenSSHMSI("", []string{payloadDir}, nil)
		if err != nil {
			u.Warn("Win32-OpenSSH MSI unavailable (%v); enable-ssh.ps1 will fall back to Windows Update capability", err)
		} else {
			answerFiles = append(answerFiles, sshMSIs...)
		}
		sshScript, err := windows.RenderSSHInstallScript(key)
		if err != nil {
			return fmt.Errorf("render SSH install script: %w", err)
		}
		scriptPath := filepath.Join(os.TempDir(), windows.SSHInstallScriptName)
		if err := os.WriteFile(scriptPath, []byte(sshScript), 0o644); err != nil {
			return fmt.Errorf("write SSH install script: %w", err)
		}
		defer os.Remove(scriptPath)
		answerFiles = append(answerFiles, scriptPath)
	} else {
		u.Warn("no host SSH public key found (~/.ssh/id_ed25519.pub); admin SSH automation disabled")
	}
	answerPath := filepath.Join(opts.StoragePath, opts.Name+"-seed.iso")
	cleanupFiles = append(cleanupFiles, answerPath)
	if err := u.Spin(ctx, "Unattended answer ISO (with SPICE guest tools)", func(context.Context) error {
		return windows.GenerateAnswerISO(answerXML, answerPath, fileSudo, answerFiles...)
	}); err != nil {
		return fmt.Errorf("Windows answer ISO: %w", err)
	}
	u.Success("Unattended answer ISO (with SPICE guest tools)")

	diskPath := filepath.Join(opts.StoragePath, opts.Name+".qcow2")
	cleanupFiles = append(cleanupFiles, diskPath)
	if err := u.Spin(ctx, fmt.Sprintf("Disk (%s)", opts.Size), func(context.Context) error {
		return storage.CreateDisk(diskPath, opts.Size, fileSudo)
	}); err != nil {
		return fmt.Errorf("primary disk: %w", err)
	}
	u.Success("Disk (%s)", opts.Size)

	diskBus := "sata"
	machine := "q35"
	if version == windows.Version7 {
		diskBus = "ide"
		machine = ""
	}

	dataPaths := make([]string, 0, len(opts.ExtraDisks))
	for i, size := range opts.ExtraDisks {
		path := filepath.Join(opts.StoragePath, fmt.Sprintf("%s-data%d.qcow2", opts.Name, i+1))
		cleanupFiles = append(cleanupFiles, path)
		label := fmt.Sprintf("Data disk %d (%s)", i+1, size)
		if err := u.Spin(ctx, label, func(context.Context) error {
			return storage.CreateDataDisk(path, size, fileSudo)
		}); err != nil {
			return fmt.Errorf("data disk %d: %w", i+1, err)
		}
		u.Success("%s", label)
		dataPaths = append(dataPaths, path)
	}

	disks := []hypervisor.DiskSpec{{Path: diskPath, Format: "qcow2", Bus: diskBus}}
	for _, path := range dataPaths {
		disks = append(disks, hypervisor.DiskSpec{Path: path, Format: "qcow2", Bus: diskBus})
	}
	disks = append(disks,
		hypervisor.DiskSpec{Path: image.Path, Device: "cdrom"},
		hypervisor.DiskSpec{Path: answerPath, Device: "cdrom"},
	)

	nics := buildNICs(opts)
	for i := range nics {
		nics[i].Model = "e1000e"
	}

	sharedMem, filesystems := windowsVirtiofsMount(shareDir)
	vmCfg := &hypervisor.VMConfig{
		Name:        opts.Name,
		RAM:         opts.RAM,
		CPUs:        opts.CPUs,
		Disks:       disks,
		NICs:        nics,
		SharedMem:   sharedMem,
		Filesystems: filesystems,
		OSVariant:   string(version),
		Machine:     machine,
		UEFI:        version.IsUEFI(),
		SecureBoot:  version.RequiresSecureBoot(),
		Graphics:    "spice,listen=127.0.0.1",
		Video:       "qxl",
		BootOrder:   []string{"hd", "cdrom"},
		NoImport:    true,
		NoSerial:    true,
	}
	if version.RequiresTPM() {
		vmCfg.TPMVersion = "2.0"
	}
	if err := configureWin11Firmware(vmCfg); err != nil {
		return err
	}
	if err := u.Spin(ctx, "VM defined and booted", func(context.Context) error {
		return hypervisor.Deploy(vmCfg, cmdSudo)
	}); err != nil {
		return fmt.Errorf("deploy: %w", err)
	}
	u.Success("VM defined and booted")
	hypervisor.PressWindowsBootKey(vmCfg.Name, cmdSudo)

	cleanupFiles = nil

	u.Println("")
	u.Heading("Windows installation started")
	u.KV("Name", opts.Name, "Image", image.Filename, "User", cfg.Username, "Console", "kdeploy view "+opts.Name)
	u.Println("Windows installation runs unattended and can take 10-30 minutes.")
	u.Println("Open the graphical console with `kdeploy view " + opts.Name + "`; run `kdeploy ip " + opts.Name + "` once Windows is up.")
	u.Println("The answer ISO contains the local administrator password; it is kept with the VM and removed by `kdeploy destroy`.")
	return nil
}

// executePreparedWindowsDeploy boots a prepared Windows golden qcow2 image
// using a copy-on-write overlay. No ISO or answer file is attached.
func executePreparedWindowsDeploy(ctx context.Context, u *ui.UI, opts DeployOptions, image detect.ScannedImage) error {
	version, err := windowsVersionForImage(image)
	if err != nil {
		return err
	}
	cmdSudo := hypervisor.NeedsSudo()
	fileSudo := hypervisor.NeedsPrivilegedPath(opts.StoragePath)

	if err := removeExistingVM(u, opts.Name, opts.StoragePath, cmdSudo); err != nil {
		return err
	}

	var cleanupFiles []string
	defer func() {
		for _, file := range cleanupFiles {
			sudoRemove(file)
		}
	}()

	u.Section(fmt.Sprintf("Creating Windows VM %q from golden image", opts.Name))
	backingFmt, err := storage.DetectFormat(image.Path, fileSudo)
	if err != nil {
		return fmt.Errorf("detect golden image format: %w", err)
	}
	diskPath := filepath.Join(opts.StoragePath, opts.Name+".qcow2")
	cleanupFiles = append(cleanupFiles, diskPath)
	if err := u.Spin(ctx, fmt.Sprintf("Disk overlay (%s)", opts.Size), func(context.Context) error {
		return storage.CreateOverlay(image.Path, diskPath, opts.Size, backingFmt, fileSudo)
	}); err != nil {
		return fmt.Errorf("overlay: %w", err)
	}
	u.Success("Disk overlay (%s)", opts.Size)

	diskBus := "sata"
	machine := "q35"
	if version == windows.Version7 {
		diskBus = "ide"
		machine = ""
	}

	dataPaths := make([]string, 0, len(opts.ExtraDisks))
	for i, size := range opts.ExtraDisks {
		path := filepath.Join(opts.StoragePath, fmt.Sprintf("%s-data%d.qcow2", opts.Name, i+1))
		cleanupFiles = append(cleanupFiles, path)
		label := fmt.Sprintf("Data disk %d (%s)", i+1, size)
		if err := u.Spin(ctx, label, func(context.Context) error {
			return storage.CreateDataDisk(path, size, fileSudo)
		}); err != nil {
			return fmt.Errorf("data disk %d: %w", i+1, err)
		}
		u.Success("%s", label)
		dataPaths = append(dataPaths, path)
	}

	disks := []hypervisor.DiskSpec{{Path: diskPath, Format: "qcow2", Bus: diskBus}}
	for _, path := range dataPaths {
		disks = append(disks, hypervisor.DiskSpec{Path: path, Format: "qcow2", Bus: diskBus})
	}
	nics := buildNICs(opts)
	for i := range nics {
		nics[i].Model = "e1000e"
	}
	shareCfg, err := config.Load(effectiveConfigPath())
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	sharedMem, filesystems := windowsVirtiofsMount(firstNonEmpty(opts.ShareDir, shareCfg.ShareDir))
	vmCfg := &hypervisor.VMConfig{
		Name:        opts.Name,
		RAM:         opts.RAM,
		CPUs:        opts.CPUs,
		Disks:       disks,
		NICs:        nics,
		SharedMem:   sharedMem,
		Filesystems: filesystems,
		OSVariant:   string(version),
		Machine:     machine,
		UEFI:        version.IsUEFI(),
		SecureBoot:  version.RequiresSecureBoot(),
		Graphics:    "spice,listen=127.0.0.1",
		Video:       "qxl",
		BootOrder:   []string{"hd"},
		NoImport:    true,
		NoSerial:    true,
	}
	if version.RequiresTPM() {
		vmCfg.TPMVersion = "2.0"
	}
	if err := configureWin11Firmware(vmCfg); err != nil {
		return err
	}
	if err := u.Spin(ctx, "VM defined and booted", func(context.Context) error {
		return hypervisor.Deploy(vmCfg, cmdSudo)
	}); err != nil {
		return fmt.Errorf("deploy: %w", err)
	}
	u.Success("VM defined and booted")

	cleanupFiles = nil

	u.Println("")
	u.Heading("Windows VM started")
	u.KV("Name", opts.Name, "Image", image.Filename, "Console", "kdeploy view "+opts.Name)
	u.Println("Open the graphical console with `kdeploy view " + opts.Name + "`; run `kdeploy ip " + opts.Name + "` once Windows networking is up.")
	return nil
}

func staticIPAddress(cidr string) string {
	ip, _, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return strings.TrimSpace(cidr)
	}
	return ip.String()
}

func parseNIC(value string) hypervisor.NICSpec {
	parts := strings.SplitN(value, ",", 2)
	nic := hypervisor.NICSpec{Network: strings.TrimSpace(parts[0])}
	if len(parts) == 2 {
		nic.MAC = strings.TrimSpace(strings.TrimPrefix(parts[1], "mac="))
	}
	return nic
}

func buildNICs(opts DeployOptions) []hypervisor.NICSpec {
	networks := opts.Networks
	if len(networks) == 0 {
		networks = []string{opts.Network}
	}
	needMAC := opts.IP != "" || len(networks) > 1
	nics := make([]hypervisor.NICSpec, 0, len(networks))
	for i, value := range networks {
		nic := parseNIC(value)
		if needMAC && nic.MAC == "" {
			nic.MAC = hypervisor.DeterministicMAC(opts.Name, fmt.Sprintf("%d", i), nic.Network)
		}
		nics = append(nics, nic)
	}
	return nics
}

func deployInterfaces(nics []hypervisor.NICSpec, opts DeployOptions) []iso.InterfaceConfig {
	if opts.IP == "" && len(nics) <= 1 {
		return nil
	}
	interfaces := make([]iso.InterfaceConfig, 0, len(nics))
	for i, nic := range nics {
		iface := iso.InterfaceConfig{MAC: nic.MAC, DHCP: true}
		if i == 0 && opts.IP != "" {
			iface.DHCP = false
			iface.Address = opts.IP
			iface.Gateway = opts.Gateway
			iface.DNS = opts.DNS
		}
		interfaces = append(interfaces, iface)
	}
	return interfaces
}

func dataDiskPaths(storagePath, name string) []string {
	paths, err := filepath.Glob(filepath.Join(storagePath, name+"-data*.qcow2"))
	if err != nil {
		return nil
	}
	return paths
}

func readPubKey(keyPath string) string {
	data, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
