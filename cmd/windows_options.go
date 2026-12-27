package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/windows"
)

func windowsVersionForImage(image detect.ScannedImage) (windows.Version, error) {
	if !image.OS.IsWindows() {
		return "", fmt.Errorf("image %q is not a Windows image", image.Filename)
	}
	return windows.ParseVersion(image.OS.OSVariant)
}

// applyWindowsDefaults raises too-small generic defaults to the minimums the
// Windows version needs. Explicitly larger user values are preserved.
func applyWindowsDefaults(opts DeployOptions, info detect.ImageInfo) DeployOptions {
	if !info.IsWindows() {
		return opts
	}
	version, err := windows.ParseVersion(info.OSVariant)
	if err != nil {
		return opts
	}
	minDisk := fmt.Sprintf("%dG", version.MinDiskGB())
	if diskSizeKB(opts.Size) < diskSizeKB(minDisk) {
		opts.Size = minDisk
	}
	if ram, err := strconv.Atoi(strings.TrimSpace(opts.RAM)); err == nil && ram < version.MinRAMMB() {
		opts.RAM = strconv.Itoa(version.MinRAMMB())
	}
	if strings.TrimSpace(opts.WindowsUser) == "" {
		opts.WindowsUser = windows.SanitizeUsername(os.Getenv("USER"))
	} else {
		opts.WindowsUser = windows.SanitizeUsername(opts.WindowsUser)
	}
	return opts
}

func warnWindowsDefaults(u *ui.UI, before, after DeployOptions) {
	if before.Size == after.Size && before.RAM == after.RAM {
		return
	}
	u.Warn("Windows requires at least %s RAM and %s disk; using %s MB RAM · %s disk.",
		after.RAM, after.Size, after.RAM, after.Size)
}

func validateDeployOptionsForImage(opts DeployOptions, image detect.ScannedImage) error {
	if !image.OS.IsWindows() {
		return nil
	}
	version, err := windowsVersionForImage(image)
	if err != nil {
		return err
	}
	if opts.IP != "" || opts.Gateway != "" || len(opts.DNS) > 0 {
		return fmt.Errorf("static networking (--ip/--gateway/--dns) is not supported for Windows unattended deployments yet; use DHCP")
	}
	if len(opts.Packages) > 0 {
		return fmt.Errorf("cloud-init packages are not supported for Windows unattended deployments")
	}
	if diskSizeKB(opts.Size) < uint64(version.MinDiskGB())*1024*1024 {
		return fmt.Errorf("%s requires at least %dG disk (got %s)", version.Label(), version.MinDiskGB(), opts.Size)
	}
	if ram, err := strconv.Atoi(strings.TrimSpace(opts.RAM)); err == nil && ram < version.MinRAMMB() {
		return fmt.Errorf("%s requires at least %d MB RAM (got %s)", version.Label(), version.MinRAMMB(), opts.RAM)
	}
	if image.OS.Provisioner == detect.ProvisionerWindowsImage {
		return nil
	}
	_, err = windows.NewConfig(version, opts.Name, opts.WindowsUser, opts.Password, opts.ProductKey)
	return err
}
