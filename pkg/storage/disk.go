package storage

import (
	"fmt"
	"os/exec"
	"syscall"

	"github.com/hazembook/kdeploy/pkg/hypervisor"
)

type DiskInfo struct {
	AvailableKB uint64
	TotalKB     uint64
}

func CheckSpace(path string) (*DiskInfo, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return nil, fmt.Errorf("statfs %s: %w", path, err)
	}
	return &DiskInfo{
		AvailableKB: stat.Bavail * uint64(stat.Bsize) / 1024,
		TotalKB:     stat.Blocks * uint64(stat.Bsize) / 1024,
	}, nil
}

func CreateOverlay(backingPath, overlayPath, size, backingFmt string, useSudo bool) error {
	args := []string{
		"qemu-img", "create", "-f", "qcow2",
		"-b", backingPath, "-F", backingFmt,
		overlayPath, size,
	}
	cmd := exec.Command(args[0], args[1:]...)
	if useSudo {
		cmd = exec.Command(hypervisor.PrivBin(), args...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("qemu-img create overlay: %w\n%s", err, out)
	}
	return nil
}

// CreateDataDisk creates a standalone qcow2 data disk.
func CreateDataDisk(path, size string, useSudo bool) error {
	return CreateDisk(path, size, useSudo)
}

// CreateDisk creates an empty standalone qcow2 disk.
func CreateDisk(path, size string, useSudo bool) error {
	args := []string{"qemu-img", "create", "-f", "qcow2", path, size}
	cmd := exec.Command(args[0], args[1:]...)
	if useSudo {
		cmd = exec.Command(hypervisor.PrivBin(), args...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("qemu-img create disk: %w\n%s", err, out)
	}
	return nil
}

func DetectFormat(path string, useSudo bool) (string, error) {
	args := []string{"qemu-img", "info", path}
	cmd := exec.Command(args[0], args[1:]...)
	if useSudo {
		cmd = exec.Command(hypervisor.PrivBin(), args...)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("qemu-img info: %w", err)
	}
	return parseFormat(string(out)), nil
}

func parseFormat(info string) string {
	for _, line := range splitLines(info) {
		if contains(line, "file format") {
			return trimAfter(trimAfter(line, ":"), " ")
		}
	}
	return "qcow2"
}
