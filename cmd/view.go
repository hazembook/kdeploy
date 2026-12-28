package cmd

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/spf13/cobra"
)

var viewSharedDir string

var viewCmd = &cobra.Command{
	Use:   "view <vm_name>",
	Short: "Open a graphical console to a VM",
	Long: `Opens the VM's graphical display with virt-viewer.
Use this for Windows guests; Linux cloud images also support ` + "`kdeploy console`" + `.
With --shared-dir, SPICE shares a host directory with spice-webdavd in the guest.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		if _, err := exec.LookPath("virt-viewer"); err != nil {
			return fmt.Errorf("virt-viewer not found; install virt-viewer (for example `sudo pacman -S virt-viewer`)")
		}
		sharedDir := ""
		if viewSharedDir != "" {
			info, err := os.Stat(viewSharedDir)
			if err != nil || !info.IsDir() {
				return fmt.Errorf("shared directory does not exist: %s", viewSharedDir)
			}
			sharedDir = viewSharedDir
		}
		u := ui.New()
		u.Status("Opening graphical console for VM %q", name)
		return hypervisor.VMView(name, hypervisor.NeedsSudo(), sharedDir)
	},
}

func init() {
	viewCmd.Flags().StringVar(&viewSharedDir, "shared-dir", "", "Host directory to share with the guest over SPICE")
	rootCmd.AddCommand(viewCmd)
}
