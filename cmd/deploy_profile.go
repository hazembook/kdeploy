package cmd

import (
	"fmt"

	"github.com/hazembook/kdeploy/pkg/config"
	"github.com/hazembook/kdeploy/pkg/deployprofile"
	"github.com/hazembook/kdeploy/pkg/windows"
	"github.com/spf13/cobra"
)

// applyDeployProfile overlays profile defaults under explicit flags and
// positional disk size (flag > positional size > profile > config > built-in).
func applyDeployProfile(cmd *cobra.Command, args []string, opts DeployOptions, name string) (DeployOptions, error) {
	if name == "" {
		return opts, nil
	}
	profiles, err := deployprofile.LoadAll()
	if err != nil {
		return DeployOptions{}, err
	}
	p, ok := profiles[name]
	if !ok {
		return DeployOptions{}, fmt.Errorf("unknown deploy profile %q; run `kdeploy profile list`", name)
	}
	if !cmd.Flags().Changed("ram") && p.RAM != "" {
		opts.RAM = p.RAM
	}
	if !cmd.Flags().Changed("cpu") && p.CPUs != "" {
		opts.CPUs = p.CPUs
	}
	if len(args) == 1 && p.Size != "" {
		opts.Size = p.Size
	}
	if p.ImageHint != "" {
		opts.ImageHint = p.ImageHint
	}
	if p.ShareDir != "" {
		opts.ShareDir = config.ExpandPath(p.ShareDir)
	}
	if p.WindowsUser != "" {
		opts.WindowsUser = windows.SanitizeUsername(p.WindowsUser)
	}
	if err := ValidateDiskSize(opts.Size); err != nil {
		return DeployOptions{}, fmt.Errorf("profile size: %w", err)
	}
	if err := ValidateRAM(opts.RAM); err != nil {
		return DeployOptions{}, fmt.Errorf("profile RAM: %w", err)
	}
	if err := ValidateCPUs(opts.CPUs); err != nil {
		return DeployOptions{}, fmt.Errorf("profile CPUs: %w", err)
	}
	return opts, nil
}
