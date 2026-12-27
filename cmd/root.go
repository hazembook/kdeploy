package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/fang"
	"github.com/charmbracelet/x/term"
	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/spf13/cobra"
)

var (
	cfgFile     string
	skipConfirm bool
	vmRAM       string
	vmCPUs      string
	vmNetworks  []string
	extraDisks  []string
	staticIP    string
	staticGW    string
	staticDNS   []string
	imagePath   string
	storagePath string
)

var rootCmd = &cobra.Command{
	Use:   "kdeploy",
	Short: "KVM VM Deployer",
	Long: `kdeploy automates the creation of KVM virtual machines
from cloud-init cloud images (qcow2) or unattended Windows ISO installs.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if reconfig, _ := cmd.Flags().GetBool("reconfig"); reconfig {
			u := ui.New()
			if !u.CanPrompt() && !skipConfirm {
				return fmt.Errorf("%w: --reconfig needs prompts; use --yes to accept defaults", ui.ErrNonInteractive)
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			_, err := runSetup(ctx, u, SetupOptions{
				Path:        cfgFile,
				Write:       true,
				Force:       true,
				Interactive: u.CanPrompt() && !skipConfirm,
			})
			if err == nil {
				u.Println("Config written to " + effectiveConfigPath())
			}
			return err
		}
		if showCfg, _ := cmd.Flags().GetBool("show-config"); showCfg {
			return showConfig(ui.New())
		}
		return cmd.Help()
	},
}

func Execute(version string) {
	configureCommandGroups()
	err := fang.Execute(
		context.Background(),
		rootCmd,
		fang.WithVersion(version),
		fang.WithNotifySignal(os.Interrupt),
		fang.WithErrorHandler(handleError),
		fang.WithoutManpage(),
	)
	if err == nil {
		return
	}
	if errors.Is(err, ui.ErrCancelled) {
		os.Exit(130)
	}
	os.Exit(1)
}

func handleError(w io.Writer, styles fang.Styles, err error) {
	if errors.Is(err, ui.ErrCancelled) {
		fmt.Fprintln(w, "Cancelled.")
		return
	}
	if !errorWriterIsTerminal(w) {
		fmt.Fprintln(w, err.Error())
		return
	}
	fang.DefaultErrorHandler(w, styles, err)
}

func errorWriterIsTerminal(w io.Writer) bool {
	writer, ok := w.(*colorprofile.Writer)
	if !ok {
		return false
	}
	file, ok := writer.Forward.(*os.File)
	return ok && term.IsTerminal(file.Fd())
}

func configureCommandGroups() {
	rootCmd.AddGroup(
		&cobra.Group{ID: "vm", Title: "VM Lifecycle"},
		&cobra.Group{ID: "inspect", Title: "Inspect"},
		&cobra.Group{ID: "images", Title: "Images"},
		&cobra.Group{ID: "config", Title: "Configuration"},
	)
	// Add the completion command before grouping so it lands in Configuration
	// instead of an ungrouped section at the top of help.
	rootCmd.InitDefaultCompletionCmd()

	for _, command := range rootCmd.Commands() {
		switch command.Name() {
		case "deploy", "destroy", "start", "shutdown", "stop", "reboot":
			command.GroupID = "vm"
		case "list", "info", "ip", "console", "view", "edit":
			command.GroupID = "inspect"
		case "lab":
			command.GroupID = "vm"
		case "download":
			command.GroupID = "images"
		case "config", "check", "completion":
			command.GroupID = "config"
		}
	}
}

func init() {
	// Only truly global behavior flags stay persistent. Resource and path
	// overrides are registered on the commands that consume them, so they do
	// not appear (or complete) where they would be ignored.
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default ~/.config/kdeploy.conf)")
	rootCmd.PersistentFlags().BoolVarP(&skipConfirm, "yes", "y", false, "Skip confirmations and use non-interactive defaults")

	_ = rootCmd.MarkPersistentFlagFilename("config")
}

// addResourceFlags registers VM sizing and network overrides.
func addResourceFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&vmRAM, "ram", "r", "", "RAM in MB (default: config or 2048)")
	cmd.Flags().StringVarP(&vmCPUs, "cpu", "c", "", "Number of vCPUs (default: config or 2)")
	cmd.Flags().StringArrayVarP(&vmNetworks, "network", "n", nil, "Virtual network (repeatable; name[,mac=AA:BB:CC:DD:EE:FF])")
}

func addImagePathFlag(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&imagePath, "image-path", "i", "", "Override image library path")
	_ = cmd.MarkFlagDirname("image-path")
}

func addStoragePathFlag(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&storagePath, "storage-path", "s", "", "Override VM storage path")
	_ = cmd.MarkFlagDirname("storage-path")
}
