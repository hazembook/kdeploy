package cmd

import (
	"fmt"
	"os/exec"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/spf13/cobra"
)

var viewCmd = &cobra.Command{
	Use:   "view <vm_name>",
	Short: "Open a graphical console to a VM",
	Long: `Opens the VM's graphical display with virt-viewer.
Use this for Windows guests; Linux cloud images also support ` + "`kdeploy console`" + `.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		if _, err := exec.LookPath("virt-viewer"); err != nil {
			return fmt.Errorf("virt-viewer not found; install virt-viewer (for example `sudo pacman -S virt-viewer`)")
		}
		u := ui.New()
		u.Status("Opening graphical console for VM %q", name)
		return hypervisor.VMView(name, hypervisor.NeedsSudo())
	},
}

func init() {
	rootCmd.AddCommand(viewCmd)
}
