package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/spf13/cobra"
)

const diskSpaceMinKB = 20 * 1024 * 1024 // 20GB

var (
	windowsProductKey string
	deployProfile     string
)

func netName(network string) string {
	return strings.Split(network, ",")[0]
}

var deployCmd = &cobra.Command{
	Use:   "deploy <vm_name> [disk_size]",
	Short: "Deploy a new VM",
	Long: `Creates and boots a new KVM virtual machine from a cloud image or
Windows installation ISO. VM name is required. Optional disk size
(default: 20G for Linux, 64G for Windows 10/11, 20G for Windows 7).`,
	Args: cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		if !u.CanPrompt() && !skipConfirm {
			return fmt.Errorf("%w: deploy needs prompts; use --yes to accept defaults", ui.ErrNonInteractive)
		}

		cfg, err := loadDeployConfig(cmd.Context(), u, effectiveConfigPath(), skipConfirm)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}

		opts, err := ResolveDeployOptions(args, cfg, DeployFlagValues{
			RAM:         vmRAM,
			CPUs:        vmCPUs,
			Networks:    vmNetworks,
			ExtraDisks:  extraDisks,
			IP:          staticIP,
			Gateway:     staticGW,
			DNS:         staticDNS,
			ImagePath:   imagePath,
			StoragePath: storagePath,
			ProductKey:  windowsProductKey,
		})
		if err != nil {
			return err
		}
		opts, err = applyDeployProfile(cmd, args, opts, deployProfile)
		if err != nil {
			return err
		}

		if err := ensureDir(opts.ImagePath); err != nil {
			return fmt.Errorf("image library: %w", err)
		}
		if err := ensureDir(opts.StoragePath); err != nil {
			return fmt.Errorf("VM storage: %w", err)
		}

		var selected detect.ScannedImage
		if skipConfirm {
			selected, err = imageByHint(opts.ImagePath, opts.ImageHint)
		} else {
			selected, err = selectImage(cmd.Context(), u, opts.ImagePath)
		}
		if err != nil {
			return err
		}

		beforeDefaults := opts
		opts = applyWindowsDefaults(opts, selected.OS)
		warnWindowsDefaults(u, beforeDefaults, opts)
		if err := validateDeployOptionsForImage(opts, selected); err != nil {
			return err
		}

		var keyPath string
		var cmdSudo bool
		preflightProvisioner := selected.OS.Provisioner
		if selected.OS.IsWindows() {
			cmdSudo, err = windowsDeployPreflight(u, opts, selected, diskSpaceMinKB)
		} else {
			keyPath, cmdSudo, err = deployPreflight(u, opts, diskSpaceMinKB)
		}
		if err != nil {
			return err
		}

		existing := hypervisor.VMExists(opts.Name, cmdSudo)
		if existing && skipConfirm {
			u.Warn("VM %q already exists; it will be destroyed and recreated.", opts.Name)
		}

		if !skipConfirm {
			opts, err = promptResources(cmd.Context(), u, opts, selected)
			if err != nil {
				return err
			}
			opts, selected, err = reviewDeploy(cmd.Context(), u, opts, selected, existing)
			if err != nil {
				return err
			}
			beforeDefaults = opts
			opts = applyWindowsDefaults(opts, selected.OS)
			warnWindowsDefaults(u, beforeDefaults, opts)
			if err := validateDeployOptionsForImage(opts, selected); err != nil {
				return err
			}
			if selected.OS.Provisioner != preflightProvisioner {
				if selected.OS.IsWindows() {
					cmdSudo, err = windowsDeployPreflight(u, opts, selected, diskSpaceMinKB)
					keyPath = ""
				} else {
					keyPath, cmdSudo, err = deployPreflight(u, opts, diskSpaceMinKB)
				}
				if err != nil {
					return err
				}
			}
		}

		return executeDeploy(cmd.Context(), u, opts, selected, keyPath)
	},
}

func ensureDir(path string) error {
	if path == "" {
		return fmt.Errorf("directory path is empty")
	}
	if err := os.MkdirAll(path, 0755); err == nil {
		return nil
	} else if !hypervisor.NeedsPrivilegedPath(path) {
		return fmt.Errorf("create %s: %w", path, err)
	}

	out, err := exec.Command(hypervisor.PrivBin(), "mkdir", "-p", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("create %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func init() {
	rootCmd.AddCommand(deployCmd)
	addResourceFlags(deployCmd)
	addImagePathFlag(deployCmd)
	addStoragePathFlag(deployCmd)
	deployCmd.Flags().StringArrayVar(&extraDisks, "disk", nil, "Extra data disk size (repeatable, e.g. 5G)")
	deployCmd.Flags().StringVar(&deployProfile, "profile", "", "Deploy profile name (`kdeploy profile list`)")
	deployCmd.Flags().StringVar(&windowsProductKey, "product-key", "", "Optional Windows product key (not stored in config)")
	deployCmd.Flags().StringVar(&staticIP, "ip", "", "Static IPv4 CIDR for the primary NIC (e.g. 192.168.0.110/24)")
	deployCmd.Flags().StringVar(&staticGW, "gateway", "", "Default gateway for a static primary NIC")
	deployCmd.Flags().StringSliceVar(&staticDNS, "dns", nil, "DNS servers for a static primary NIC")
}
