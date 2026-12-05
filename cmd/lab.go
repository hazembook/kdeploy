package cmd

import (
	"context"
	"fmt"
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
	"github.com/hazembook/kdeploy/pkg/lab"
	"github.com/hazembook/kdeploy/pkg/ssh"
	"github.com/hazembook/kdeploy/pkg/storage"
	"github.com/spf13/cobra"
)

var (
	labReplace       bool
	labKeepOnFailure bool
)

var labCmd = &cobra.Command{
	Use:   "lab",
	Short: "Manage multi-VM lab environments",
	Long: `Create, inspect, and remove declarative multi-VM labs.

Profiles are embedded in kdeploy and can be overridden with a YAML file of the
same name in ~/.config/kdeploy/labs/.`,
}

var labListCmd = &cobra.Command{
	Use:   "list",
	Short: "List available lab profiles",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		profiles, err := lab.LoadAll()
		if err != nil {
			return err
		}
		if len(profiles) == 0 {
			u.Println("No lab profiles found.")
			return nil
		}
		states, err := lab.ListStates()
		if err != nil {
			return err
		}
		applied := map[string]bool{}
		for _, state := range states {
			applied[state.Name] = true
		}

		rows := make([][]string, 0, len(profiles))
		for _, name := range lab.Names(profiles) {
			profile := profiles[name]
			network := profile.Network.Name
			if network == "" {
				network = "default (dhcp)"
			}
			status := "no"
			if applied[name] {
				status = "yes"
			}
			rows = append(rows, []string{
				name,
				fmt.Sprintf("%d", len(profile.Nodes)),
				network,
				status,
				profile.Description,
			})
		}
		u.Table([]string{"Profile", "Nodes", "Network", "Applied", "Description"}, rows)
		return nil
	},
}

var labShowCmd = &cobra.Command{
	Use:   "show <profile>",
	Short: "Show a lab profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		profiles, err := lab.LoadAll()
		if err != nil {
			return err
		}
		profile, ok := profiles[args[0]]
		if !ok {
			return fmt.Errorf("unknown lab profile %q; run `kdeploy lab list`", args[0])
		}
		renderLabProfile(u, profile)
		return nil
	},
}

var labApplyCmd = &cobra.Command{
	Use:   "apply <profile>",
	Short: "Create a lab environment",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		if !u.CanPrompt() && !skipConfirm {
			return fmt.Errorf("%w: lab apply needs confirmation; use --yes", ui.ErrNonInteractive)
		}

		cfg, err := loadDeployConfig(cmd.Context(), u, effectiveConfigPath(), skipConfirm)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if strings.TrimSpace(imagePath) != "" {
			cfg.ImagePath = config.ExpandPath(imagePath)
		}
		if strings.TrimSpace(storagePath) != "" {
			cfg.StoragePath = config.ExpandPath(storagePath)
		}
		profiles, err := lab.LoadAll()
		if err != nil {
			return err
		}
		profile, ok := profiles[args[0]]
		if !ok {
			return fmt.Errorf("unknown lab profile %q; run `kdeploy lab list`", args[0])
		}

		images, err := detect.Scan(cfg.ImagePath)
		if err != nil {
			return fmt.Errorf("scan images: %w", err)
		}
		resolved, err := lab.Resolve(profile, images, cfg.StoragePath)
		if err != nil {
			return err
		}

		if err := ensureDir(cfg.ImagePath); err != nil {
			return fmt.Errorf("image library: %w", err)
		}
		if err := ensureDir(resolved.StoragePath); err != nil {
			return fmt.Errorf("VM storage: %w", err)
		}

		keyPath, cmdSudo, err := deployPreflight(u, DeployOptions{
			StoragePath: resolved.StoragePath,
			Networks:    []string{"default"},
		}, labDiskSpaceKB(resolved))
		if err != nil {
			return err
		}

		if !skipConfirm {
			renderLabReview(u, resolved)
			confirm := false
			if err := u.Confirm(cmd.Context(), fmt.Sprintf("Create lab %q?", resolved.Profile.Name), &confirm); err != nil {
				return err
			}
			if !confirm {
				return fmt.Errorf("lab apply cancelled")
			}
		}

		return executeLabApply(cmd.Context(), u, resolved, cfg.DefaultPass, keyPath, cmdSudo)
	},
}

var labDestroyCmd = &cobra.Command{
	Use:   "destroy <profile>",
	Short: "Destroy an applied lab and its resources",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		if !u.CanPrompt() && !skipConfirm {
			return fmt.Errorf("%w: lab destroy needs confirmation; use --yes", ui.ErrNonInteractive)
		}
		state, err := lab.LoadState(args[0])
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("lab %q is not applied; run `kdeploy lab list`", args[0])
			}
			return fmt.Errorf("lab state: %w", err)
		}
		if len(state.Nodes) == 0 && state.Network == "" {
			return fmt.Errorf("lab %q has no recorded resources", args[0])
		}

		nodeNames := make([]string, 0, len(state.Nodes))
		for _, node := range state.Nodes {
			nodeNames = append(nodeNames, node.Name)
		}
		u.Panel("Lab removal plan",
			"Lab", state.Name,
			"Network", firstNonEmpty(state.Network, "default"),
			"Nodes", strings.Join(nodeNames, ", "),
			"Storage", state.StoragePath,
		)
		if !skipConfirm {
			confirm := false
			if err := u.Confirm(cmd.Context(), fmt.Sprintf("Destroy lab %q and remove its VMs and disks?", state.Name), &confirm); err != nil {
				return err
			}
			if !confirm {
				return fmt.Errorf("lab destroy cancelled")
			}
		}

		cmdSudo := hypervisor.NeedsSudo()
		for _, node := range state.Nodes {
			u.Status("Destroying %s", node.Name)
			if err := destroyLabNode(node, state.StoragePath, cmdSudo); err != nil {
				return fmt.Errorf("destroy %s: %w", node.Name, err)
			}
		}
		if state.NetworkCreated && state.Network != "" {
			u.Status("Removing network %s", state.Network)
			if err := removeLabNetwork(u, state.Network, cmdSudo); err != nil {
				return fmt.Errorf("remove network: %w", err)
			}
		}
		if err := lab.DeleteState(state.Name); err != nil {
			return fmt.Errorf("remove lab state: %w", err)
		}
		u.Success("Lab %q destroyed", state.Name)
		return nil
	},
}

func renderLabProfile(u *ui.UI, profile lab.Profile) {
	u.Heading(profile.Name)
	if profile.Description != "" {
		u.Println(profile.Description)
	}
	network := profile.Network.Name
	if network == "" {
		network = "default (dhcp)"
	}
	u.KV("Network", network, "Nodes", fmt.Sprintf("%d", len(profile.Nodes)))

	rows := make([][]string, 0, len(profile.Nodes))
	for _, node := range profile.Nodes {
		nics := make([]string, 0, len(node.NICs))
		for _, nic := range node.NICs {
			label := nic.Network
			if nic.IP != "" {
				label += " " + nic.IP
			}
			nics = append(nics, label)
		}
		rows = append(rows, []string{
			node.Name,
			node.Image,
			fmt.Sprintf("%d / %dMB", node.CPUs, node.RAM),
			strings.Join(node.Disks, ", "),
			strings.Join(nics, "; "),
		})
	}
	u.Table([]string{"Node", "Image", "CPU / RAM", "Disks", "NICs"}, rows)
}

func renderLabReview(u *ui.UI, resolved lab.Resolved) {
	pairs := []string{
		"Lab", resolved.Profile.Name,
		"Storage", resolved.StoragePath,
	}
	network := resolved.Network.Name
	if network == "" {
		network = "default (dhcp)"
	}
	pairs = append(pairs, "Network", network)
	for _, node := range resolved.Nodes {
		disks := append([]string{node.PrimarySize}, node.DataDiskSizes...)
		ips := make([]string, 0, len(node.NICs))
		for _, nic := range node.NICs {
			label := nic.Network
			if nic.IP != "" {
				label += " " + nic.IP
			}
			ips = append(ips, label)
		}
		pairs = append(pairs,
			"Node "+node.Name,
			fmt.Sprintf("%s · %s vCPU · %sMB · %s · %s",
				node.Image.Filename, node.CPUs, node.RAM,
				strings.Join(disks, "+"), strings.Join(ips, ", ")),
		)
	}
	u.Panel("Lab review", pairs...)
}

func executeLabApply(ctx context.Context, u *ui.UI, resolved lab.Resolved, password, keyPath string, cmdSudo bool) error {
	fileSudo := hypervisor.NeedsPrivilegedPath(resolved.StoragePath)
	password = firstNonEmpty(password, builtinPassword)
	hash, err := iso.HashPassword(password)
	if err != nil {
		return fmt.Errorf("password hash: %w", err)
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

	state := &lab.State{
		Name:        resolved.Profile.Name,
		StoragePath: resolved.StoragePath,
	}
	if resolved.Network.Name != "" {
		created, err := hypervisor.EnsureNetwork(resolved.Network, cmdSudo)
		if err != nil {
			return fmt.Errorf("lab network: %w", err)
		}
		state.Network = resolved.Network.Name
		state.NetworkCreated = created
		if created {
			u.Success("Network %s created", resolved.Network.Name)
		} else {
			u.Success("Network %s reused", resolved.Network.Name)
		}
		if bridge, err := hypervisor.NetworkBridge(resolved.Network.Name, cmdSudo); err == nil {
			u.Status("Configuring firewall for bridge %s", bridge)
			if err := check.EnsureFirewallRule(bridge, cmdSudo); err != nil {
				u.Warn("Firewall rule for bridge %s: %v", bridge, err)
			}
		}
	}

	success := false
	defer func() {
		if success {
			return
		}
		if labKeepOnFailure {
			_ = lab.SaveState(state)
			return
		}
		u.Warn("Cleaning up partially created lab %q", resolved.Profile.Name)
		for _, node := range state.Nodes {
			_ = destroyLabNode(node, resolved.StoragePath, cmdSudo)
		}
		if state.NetworkCreated && state.Network != "" {
			_ = removeLabNetwork(u, state.Network, cmdSudo)
		}
		_ = lab.DeleteState(state.Name)
	}()

	for _, node := range resolved.Nodes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if hypervisor.VMExists(node.Name, cmdSudo) {
			if !labReplace {
				return fmt.Errorf("VM %q already exists; use --replace or destroy it first", node.Name)
			}
			u.Status("Replacing existing VM %q", node.Name)
			if err := destroyLabNode(lab.StateNode{Name: node.Name}, resolved.StoragePath, cmdSudo); err != nil {
				return fmt.Errorf("replace %s: %w", node.Name, err)
			}
		}

		u.Section(fmt.Sprintf("Creating %s", node.Name))
		seedPath := filepath.Join(resolved.StoragePath, node.Name+"-seed.iso")
		overlayPath := filepath.Join(resolved.StoragePath, node.Name+".qcow2")
		stateNode := lab.StateNode{
			Name:  node.Name,
			Disks: append([]string{overlayPath, seedPath}, node.DataDisks...),
		}
		state.Nodes = append(state.Nodes, stateNode)

		cloudData := &iso.CloudInitData{
			Hostname:     node.Name,
			InstanceID:   fmt.Sprintf("%s-%d", node.Name, time.Now().Unix()),
			SSHPublicKey: readPubKey(keyPath),
			PasswordHash: hash,
			Username:     os.Getenv("USER"),
			Packages:     node.Packages,
			Interfaces:   node.Interfaces(),
			Files:        node.Files,
			RunCmd:       node.RunCmd,
		}
		if err := u.Spin(ctx, "Cloud-init seed", func(context.Context) error {
			return iso.GenerateSeedISO(cloudData, seedPath, fileSudo)
		}); err != nil {
			return fmt.Errorf("%s cloud-init: %w", node.Name, err)
		}

		backingFmt, err := storage.DetectFormat(node.Image.Path, fileSudo)
		if err != nil {
			return fmt.Errorf("%s backing format: %w", node.Name, err)
		}
		if err := u.Spin(ctx, fmt.Sprintf("Disk overlay (%s)", node.PrimarySize), func(context.Context) error {
			return storage.CreateOverlay(node.Image.Path, overlayPath, node.PrimarySize, backingFmt, fileSudo)
		}); err != nil {
			return fmt.Errorf("%s overlay: %w", node.Name, err)
		}
		for i, size := range node.DataDiskSizes {
			path := node.DataDisks[i]
			label := fmt.Sprintf("Data disk %d (%s)", i+1, size)
			if err := u.Spin(ctx, label, func(context.Context) error {
				return storage.CreateDataDisk(path, size, fileSudo)
			}); err != nil {
				return fmt.Errorf("%s %s: %w", node.Name, label, err)
			}
		}

		disks := []hypervisor.DiskSpec{{Path: overlayPath}}
		for _, path := range node.DataDisks {
			disks = append(disks, hypervisor.DiskSpec{Path: path})
		}
		disks = append(disks, hypervisor.DiskSpec{Path: seedPath, Device: "cdrom"})
		nics := make([]hypervisor.NICSpec, 0, len(node.NICs))
		for _, nic := range node.NICs {
			nics = append(nics, hypervisor.NICSpec{Network: nic.Network, MAC: nic.MAC})
		}

		vmCfg := &hypervisor.VMConfig{
			Name:      node.Name,
			RAM:       node.RAM,
			CPUs:      node.CPUs,
			Disks:     disks,
			NICs:      nics,
			OSVariant: node.Image.OS.OSVariant,
		}
		if err := u.Spin(ctx, "VM defined and booted", func(context.Context) error {
			return hypervisor.Deploy(vmCfg, cmdSudo)
		}); err != nil {
			return fmt.Errorf("%s deploy: %w", node.Name, err)
		}

		ip := node.PrimaryIP()
		if ip == "" {
			primaryNetwork := netName(node.NICs[0].Network)
			if err := u.Spin(ctx, "IP address", func(context.Context) error {
				var err error
				ip, err = hypervisor.WaitForIP(node.Name, primaryNetwork, cmdSudo, 120*time.Second)
				return err
			}); err != nil {
				return fmt.Errorf("%s ip discovery: %w", node.Name, err)
			}
		}
		_ = exec.Command("ssh-keygen", "-R", ip).Run()
		if err := u.Spin(ctx, "SSH ready", func(context.Context) error {
			return ssh.WaitForSSH(ip, 120*time.Second)
		}); err != nil {
			u.Warn("%s: %v; try `kdeploy console %s`", node.Name, err, node.Name)
		}
		if err := ssh.WriteHostConfig(node.Name, ip, os.Getenv("USER"), keyPath, includeDir); err != nil {
			return fmt.Errorf("%s ssh config: %w", node.Name, err)
		}
		state.Nodes[len(state.Nodes)-1].IP = ip
		if err := lab.SaveState(state); err != nil {
			return fmt.Errorf("save lab state: %w", err)
		}
		u.Success("%s ready at %s", node.Name, ip)
	}

	if err := lab.SaveState(state); err != nil {
		return fmt.Errorf("save lab state: %w", err)
	}
	success = true

	u.Println("")
	u.Heading("Lab ready")
	u.KV("Lab", resolved.Profile.Name, "Network", firstNonEmpty(resolved.Network.Name, "default"))
	rows := make([][]string, 0, len(state.Nodes))
	for _, node := range state.Nodes {
		rows = append(rows, []string{node.Name, node.IP, "ssh " + node.Name})
	}
	u.Table([]string{"Node", "IP", "SSH"}, rows)
	return nil
}

// labDiskSpaceKB sums the nominal disk sizes of every node so the preflight
// check fails before a long multi-node apply runs out of space.
func labDiskSpaceKB(resolved lab.Resolved) uint64 {
	var total uint64
	for _, node := range resolved.Nodes {
		total += diskSizeKB(node.PrimarySize)
		for _, size := range node.DataDiskSizes {
			total += diskSizeKB(size)
		}
	}
	if total == 0 {
		return diskSpaceMinKB
	}
	return total
}

// removeLabNetwork removes the ufw route rule for a lab network before
// undefining it, so destroying a lab does not leave a rule pointing at a
// bridge that no longer exists. Firewall cleanup is best-effort: the network
// still has to be removed when ufw is unavailable or the rule is already gone.
func removeLabNetwork(u *ui.UI, name string, cmdSudo bool) error {
	if bridge, err := hypervisor.NetworkBridge(name, cmdSudo); err == nil && bridge != "" {
		removed, err := check.RemoveFirewallRule(bridge, cmdSudo)
		if err != nil {
			u.Warn("Firewall rule for bridge %s: %v", bridge, err)
		} else if removed {
			u.Status("Removed firewall rule for bridge %s", bridge)
		}
	}
	return hypervisor.UndefineNetwork(name, cmdSudo)
}

func destroyLabNode(node lab.StateNode, storagePath string, cmdSudo bool) error {
	if hypervisor.VMExists(node.Name, cmdSudo) {
		if err := hypervisor.Destroy(node.Name, cmdSudo); err != nil {
			return err
		}
	}
	disks := append([]string(nil), node.Disks...)
	disks = append(disks,
		filepath.Join(storagePath, node.Name+".qcow2"),
		filepath.Join(storagePath, node.Name+"-seed.iso"),
	)
	disks = append(disks, dataDiskPaths(storagePath, node.Name)...)
	seen := map[string]bool{}
	for _, path := range disks {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		if err := sudoRemove(path); err != nil {
			return err
		}
	}
	if includeDir, err := ssh.IncludeDir(); err == nil {
		if err := ssh.RemoveHostConfig(node.Name, includeDir); err != nil {
			return err
		}
	}
	return nil
}

func init() {
	rootCmd.AddCommand(labCmd)
	labCmd.AddCommand(labListCmd, labShowCmd, labApplyCmd, labDestroyCmd)
	addImagePathFlag(labApplyCmd)
	addStoragePathFlag(labApplyCmd)
	labApplyCmd.Flags().BoolVar(&labReplace, "replace", false, "Replace VMs that already exist")
	labApplyCmd.Flags().BoolVar(&labKeepOnFailure, "keep-on-failure", false, "Keep partially created resources after a failure")
}
