package cmd

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/config"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/spf13/cobra"
)

var (
	viewSharedDir   string
	viewNoSharedDir bool
)

var viewCmd = &cobra.Command{
	Use:   "view <vm_name>",
	Short: "Open a graphical console to a VM",
	Long: `Opens the VM's graphical display with virt-viewer.
Use this for Windows guests; Linux cloud images also support ` + "`kdeploy console`" + `.
For SPICE guests (including all Windows VMs created by kdeploy), the configured
SHARE_DIR is shared automatically via spice-webdavd; use --no-shared-dir to
disable it or --shared-dir to override it.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		if _, err := exec.LookPath("virt-viewer"); err != nil {
			return fmt.Errorf("virt-viewer not found; install virt-viewer (for example `sudo pacman -S virt-viewer`)")
		}
		sharedDir := ""
		if !viewNoSharedDir {
			if cmd.Flags().Changed("shared-dir") {
				info, err := os.Stat(viewSharedDir)
				if err != nil || !info.IsDir() {
					return fmt.Errorf("shared directory does not exist: %s", viewSharedDir)
				}
				sharedDir = config.ExpandPath(viewSharedDir)
			} else {
				cfg, err := config.Load(effectiveConfigPath())
				if err != nil {
					return fmt.Errorf("load config: %w", err)
				}
				if info, err := os.Stat(cfg.ShareDir); err == nil && info.IsDir() {
					sharedDir = cfg.ShareDir
				}
			}
		}
		u := ui.New()
		u.Status("Opening graphical console for VM %q", name)
		return hypervisor.VMView(name, hypervisor.NeedsSudo(), sharedDir)
	},
}

func init() {
	viewCmd.Flags().StringVar(&viewSharedDir, "shared-dir", "", "Host directory to share with the guest over SPICE (default: SHARE_DIR)")
	viewCmd.Flags().BoolVar(&viewNoSharedDir, "no-shared-dir", false, "Disable SPICE folder sharing for this session")
	rootCmd.AddCommand(viewCmd)
}
