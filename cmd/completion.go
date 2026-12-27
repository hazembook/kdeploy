package cmd

import (
	"sort"
	"strings"

	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/hazembook/kdeploy/pkg/lab"
	"github.com/spf13/cobra"
)

// Completion is best-effort and stays quiet: a failed lookup returns no
// suggestions instead of writing an error into the shell.

func completeVMNames(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	// Use the unprivileged virsh path so Tab never triggers a sudo prompt.
	entries, err := hypervisor.List(false)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, toComplete) {
			names = append(names, entry.Name)
		}
	}
	sort.Strings(names)
	return names, cobra.ShellCompDirectiveNoFileComp
}

func completeLabProfiles(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	profiles, err := lab.LoadAll()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		if strings.HasPrefix(name, toComplete) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, cobra.ShellCompDirectiveNoFileComp
}

func completeAppliedLabs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	states, err := lab.ListStates()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(states))
	for _, state := range states {
		if strings.HasPrefix(state.Name, toComplete) {
			names = append(names, state.Name)
		}
	}
	sort.Strings(names)
	return names, cobra.ShellCompDirectiveNoFileComp
}

func completeImageKeys(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	keys := make([]string, 0)
	for _, entry := range buildCatalog() {
		if strings.HasPrefix(entry.Key, toComplete) {
			keys = append(keys, entry.Key)
		}
	}
	sort.Strings(keys)
	return keys, cobra.ShellCompDirectiveNoFileComp
}

func init() {
	for _, command := range []*cobra.Command{
		destroyCmd, startCmd, stopCmd, rebootCmd, shutdownCmd,
		consoleCmd, viewCmd, editCmd, getIPCmd, infoCmd,
	} {
		command.ValidArgsFunction = completeVMNames
	}
	labShowCmd.ValidArgsFunction = completeLabProfiles
	labApplyCmd.ValidArgsFunction = completeLabProfiles
	labDestroyCmd.ValidArgsFunction = completeAppliedLabs
	downloadCmd.ValidArgsFunction = completeImageKeys
}
