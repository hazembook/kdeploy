package cmd

import (
	"fmt"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/config"
	"github.com/hazembook/kdeploy/pkg/deployprofile"
	"github.com/spf13/cobra"
)

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Manage named deploy profiles",
	Long: `Inspect reusable deploy presets. Embedded profiles live with kdeploy;
add or override them in ~/.config/kdeploy/profiles/<name>.yaml and apply one
with ` + "`kdeploy deploy --profile <name> <vm_name>`" + `.`,
}

var profileListCmd = &cobra.Command{
	Use:   "list",
	Short: "List deploy profiles",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		profiles, err := deployprofile.LoadAll()
		if err != nil {
			return err
		}
		u := ui.New()
		rows := make([][]string, 0, len(profiles))
		for _, name := range deployprofile.Names(profiles) {
			p := profiles[name]
			rows = append(rows, []string{name, p.Size, p.RAM, p.CPUs, p.Description})
		}
		u.Table([]string{"Profile", "Size", "RAM", "CPUs", "Description"}, rows)
		return nil
	},
}

var profileShowCmd = &cobra.Command{
	Use:   "show <profile>",
	Short: "Show a deploy profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		profiles, err := deployprofile.LoadAll()
		if err != nil {
			return err
		}
		p, ok := profiles[args[0]]
		if !ok {
			return fmt.Errorf("unknown deploy profile %q; run `kdeploy profile list`", args[0])
		}
		u := ui.New()
		u.Heading("Deploy profile " + p.Name)
		u.Table([]string{"Setting", "Value"}, [][]string{
			{"Description", p.Description},
			{"Disk size", p.Size},
			{"RAM", p.RAM},
			{"CPUs", p.CPUs},
			{"Image hint", p.ImageHint},
			{"Windows user", p.WindowsUser},
			{"Share directory", config.ExpandPath(p.ShareDir)},
			{"SPICE", fmt.Sprintf("%t", p.Spice)},
			{"virtiofs", fmt.Sprintf("%t", p.Virtiofs)},
			{"Admin SSH", fmt.Sprintf("%t", p.AdminSSH)},
		})
		return nil
	},
}

func init() {
	profileCmd.AddCommand(profileListCmd, profileShowCmd)
	rootCmd.AddCommand(profileCmd)
}
