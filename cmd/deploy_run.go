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
	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/hazembook/kdeploy/pkg/iso"
	"github.com/hazembook/kdeploy/pkg/ssh"
	"github.com/hazembook/kdeploy/pkg/storage"
)

// deployPreflight runs the full KVM/libvirt/disk/network/SSH preflight used by
// deploy (unlike the tool-focused `check` command).
func deployPreflight(u *ui.UI, opts DeployOptions, minDiskKB uint64) (keyPath string, cmdSudo bool, err error) {
	cmdSudo = hypervisor.NeedsSudo()
	u.Section("Pre-flight checks")

	results := append(check.All(opts.StoragePath, minDiskKB), check.RequiredTools()...)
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
		return "", cmdSudo, fmt.Errorf("pre-flight check failed: %s", strings.Join(failures, "; "))
	}

	keyPath, err = check.EnsureSSHKey()
	if err != nil {
		return "", cmdSudo, fmt.Errorf("ssh key: %w", err)
	}
	u.Success("SSH key (%s)", keyPath)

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
			return "", cmdSudo, fmt.Errorf("default network: %w", err)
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

	return keyPath, cmdSudo, nil
}

// executeDeploy is the destructive half of deploy. It is called only after the
// interactive review (or directly with --yes).
func executeDeploy(ctx context.Context, u *ui.UI, opts DeployOptions, image detect.ScannedImage, keyPath string) error {
	cmdSudo := hypervisor.NeedsSudo()
	fileSudo := hypervisor.NeedsPrivilegedPath(opts.StoragePath)

	var cleanupFiles []string
	defer func() {
		for _, file := range cleanupFiles {
			sudoRemove(file)
		}
	}()

	if hypervisor.VMExists(opts.Name, cmdSudo) {
		u.Status("Replacing existing VM %q", opts.Name)
		if err := hypervisor.Destroy(opts.Name, cmdSudo); err != nil {
			return fmt.Errorf("replace existing VM: %w", err)
		}
		if hypervisor.VMExists(opts.Name, cmdSudo) {
			return fmt.Errorf("VM %q still exists after virsh undefine", opts.Name)
		}
		paths := append([]string{
			filepath.Join(opts.StoragePath, opts.Name+".qcow2"),
			filepath.Join(opts.StoragePath, opts.Name+"-seed.iso"),
		}, dataDiskPaths(opts.StoragePath, opts.Name)...)
		for _, path := range paths {
			if err := sudoRemove(path); err != nil {
				return err
			}
		}
		if includeDir, err := ssh.IncludeDir(); err == nil {
			if err := ssh.RemoveHostConfig(opts.Name, includeDir); err != nil {
				return err
			}
		}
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
