package cmd

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/hazembook/kdeploy/pkg/windows"
)

var (
	vmNamePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	diskSizePattern = regexp.MustCompile(`^[1-9][0-9]*[GgMmTt]$`)
	networkPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	macPattern      = regexp.MustCompile(`^[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}$`)
	packagePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:-]*$`)
)

// ValidateVMName rejects names that libvirt cannot represent consistently.
func ValidateVMName(name string) error {
	if !vmNamePattern.MatchString(name) {
		return fmt.Errorf("invalid VM name %q: use 1-64 letters, digits, dots, underscores, or hyphens, starting with a letter or digit", name)
	}
	return nil
}

// ValidateDiskSize requires an explicit G, M, or T suffix so qemu-img never
// receives an ambiguous bare byte count.
func ValidateDiskSize(size string) error {
	if !diskSizePattern.MatchString(size) {
		return fmt.Errorf("invalid disk size %q: use a positive number with G, M, or T (for example 20G)", size)
	}
	return nil
}

// diskSizeKB converts a validated disk size such as 20G into KiB.
func diskSizeKB(size string) uint64 {
	size = strings.TrimSpace(size)
	if len(size) < 2 {
		return 0
	}
	n, err := strconv.ParseUint(size[:len(size)-1], 10, 64)
	if err != nil {
		return 0
	}
	switch size[len(size)-1] {
	case 'G', 'g':
		return n * 1024 * 1024
	case 'M', 'm':
		return n * 1024
	case 'T', 't':
		return n * 1024 * 1024 * 1024
	}
	return 0
}

// ValidateRAM validates a positive memory value in megabytes.
func ValidateRAM(ram string) error {
	return validatePositiveInt("RAM", ram)
}

// ValidateCPUs validates a positive vCPU count.
func ValidateCPUs(cpus string) error {
	return validatePositiveInt("vCPUs", cpus)
}

func validatePositiveInt(label, value string) error {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n <= 0 {
		return fmt.Errorf("invalid %s %q: use a positive integer", label, value)
	}
	return nil
}

// ValidateNetwork accepts a libvirt network name or name,mac=MAC.
func ValidateNetwork(network string) error {
	parts := strings.SplitN(network, ",", 2)
	if len(parts) == 0 || !networkPattern.MatchString(parts[0]) {
		return fmt.Errorf("invalid network %q: use a network name, optionally followed by ,mac=AA:BB:CC:DD:EE:FF", network)
	}
	if len(parts) == 1 {
		return nil
	}
	suffix := parts[1]
	if !strings.HasPrefix(suffix, "mac=") {
		return fmt.Errorf("invalid network %q: the only supported suffix is mac=AA:BB:CC:DD:EE:FF", network)
	}
	mac := strings.TrimPrefix(suffix, "mac=")
	if !macPattern.MatchString(mac) {
		return fmt.Errorf("invalid MAC address %q", mac)
	}
	return nil
}

// validateNetworks validates a space-separated list of network specs from the
// interactive form.
func validateNetworks(value string) error {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return fmt.Errorf("at least one network is required")
	}
	for _, network := range fields {
		if err := ValidateNetwork(network); err != nil {
			return err
		}
	}
	return nil
}

// ValidateStaticNetwork validates optional static addressing for the primary
// NIC. Gateway and DNS are only meaningful with --ip.
func ValidateStaticNetwork(ip, gateway string, dns []string) error {
	ip = strings.TrimSpace(ip)
	gateway = strings.TrimSpace(gateway)
	if ip == "" {
		if gateway != "" || len(dns) > 0 {
			return fmt.Errorf("--gateway and --dns require --ip")
		}
		return nil
	}
	parsed, _, err := net.ParseCIDR(ip)
	if err != nil || parsed.To4() == nil {
		return fmt.Errorf("invalid static IP %q: use IPv4 CIDR such as 192.168.0.110/24", ip)
	}
	if gateway != "" {
		if g := net.ParseIP(gateway); g == nil || g.To4() == nil {
			return fmt.Errorf("invalid gateway %q", gateway)
		}
	}
	for _, server := range dns {
		if d := net.ParseIP(strings.TrimSpace(server)); d == nil || d.To4() == nil {
			return fmt.Errorf("invalid DNS server %q", server)
		}
	}
	return nil
}

// ValidateProductKey checks an optional Windows product key.
func ValidateProductKey(key string) error {
	return windows.ValidateProductKey(key)
}

// ValidatePackages rejects package tokens that could be interpreted as flags
// or shell fragments by the cloud-init installer.
func ValidatePackages(packages []string) error {
	for _, pkg := range packages {
		if !packagePattern.MatchString(pkg) {
			return fmt.Errorf("invalid package name %q", pkg)
		}
	}
	return nil
}
