// Package lab defines declarative multi-VM lab profiles and their applied
// state. It deliberately owns no terminal or command policy.
package lab

import (
	"bytes"
	"embed"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"gopkg.in/yaml.v3"
)

//go:embed profiles/*.yaml
var embeddedProfiles embed.FS

const (
	DefaultCPUs = 2
	DefaultRAM  = 2048
	DefaultDisk = "20G"
)

// Profile is a complete lab description.
type Profile struct {
	Version     int     `yaml:"version"`
	Name        string  `yaml:"name"`
	Description string  `yaml:"description"`
	Network     Network `yaml:"network"`
	Nodes       []Node  `yaml:"nodes"`
}

// Network describes the optional libvirt network owned by a lab.
type Network struct {
	Name         string        `yaml:"name"`
	Mode         string        `yaml:"mode"`
	Subnet       string        `yaml:"subnet"`
	Gateway      string        `yaml:"gateway"`
	DHCP         bool          `yaml:"dhcp"`
	Reservations []Reservation `yaml:"reservations"`
}

type Reservation struct {
	MAC      string `yaml:"mac"`
	IP       string `yaml:"ip"`
	Hostname string `yaml:"hostname"`
}

// Node is one VM in a lab.
type Node struct {
	Name     string   `yaml:"name"`
	Image    string   `yaml:"image"`
	CPUs     int      `yaml:"cpus"`
	RAM      int      `yaml:"ram"`
	Disks    []string `yaml:"disks"`
	NICs     []NIC    `yaml:"nics"`
	Packages []string `yaml:"packages"`
	Files    []File   `yaml:"files"`
	RunCmd   []string `yaml:"runcmd"`
}

// NIC is one network interface on a node.
type NIC struct {
	Network string   `yaml:"network"`
	MAC     string   `yaml:"mac"`
	IP      string   `yaml:"ip"`
	Gateway string   `yaml:"gateway"`
	DNS     []string `yaml:"dns"`
}

// File is a cloud-init write_files entry.
type File struct {
	Path        string `yaml:"path"`
	Content     string `yaml:"content"`
	Permissions string `yaml:"permissions"`
}

var (
	namePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	diskPattern    = regexp.MustCompile(`^[1-9][0-9]*[GgMmTt]$`)
	macPattern     = regexp.MustCompile(`^[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}$`)
	packagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:-]*$`)
)

func (p *Profile) applyDefaults() {
	for i := range p.Nodes {
		node := &p.Nodes[i]
		if node.CPUs == 0 {
			node.CPUs = DefaultCPUs
		}
		if node.RAM == 0 {
			node.RAM = DefaultRAM
		}
		if len(node.Disks) == 0 {
			node.Disks = []string{DefaultDisk}
		}
		if len(node.NICs) == 0 {
			node.NICs = []NIC{{Network: "default"}}
		}
	}
}

// Validate checks a profile before anything destructive happens.
func (p Profile) Validate() error {
	if p.Version != 1 {
		return fmt.Errorf("profile %q: unsupported version %d", p.Name, p.Version)
	}
	if !namePattern.MatchString(p.Name) {
		return fmt.Errorf("invalid profile name %q", p.Name)
	}
	if len(p.Nodes) == 0 {
		return fmt.Errorf("profile %q has no nodes", p.Name)
	}
	if p.Network.Name != "" {
		spec := hypervisor.NetworkSpec{
			Name:    p.Network.Name,
			Mode:    p.Network.Mode,
			Subnet:  p.Network.Subnet,
			Gateway: p.Network.Gateway,
			DHCP:    p.Network.DHCP,
		}
		for _, reservation := range p.Network.Reservations {
			spec.Reservations = append(spec.Reservations, hypervisor.DHCPReservation{
				MAC: reservation.MAC, IP: reservation.IP, Hostname: reservation.Hostname,
			})
		}
		if err := hypervisor.ValidateNetworkSpec(spec); err != nil {
			return fmt.Errorf("profile %q network: %w", p.Name, err)
		}
	}

	seenNodes := map[string]bool{}
	seenMACs := map[string]bool{}
	for _, node := range p.Nodes {
		if !namePattern.MatchString(node.Name) {
			return fmt.Errorf("profile %q: invalid node name %q", p.Name, node.Name)
		}
		if seenNodes[node.Name] {
			return fmt.Errorf("profile %q: duplicate node %q", p.Name, node.Name)
		}
		seenNodes[node.Name] = true
		if strings.TrimSpace(node.Image) == "" {
			return fmt.Errorf("profile %q node %q: image is required", p.Name, node.Name)
		}
		if node.CPUs <= 0 || node.RAM <= 0 {
			return fmt.Errorf("profile %q node %q: cpus and ram must be positive", p.Name, node.Name)
		}
		for _, disk := range node.Disks {
			if !diskPattern.MatchString(disk) {
				return fmt.Errorf("profile %q node %q: invalid disk size %q", p.Name, node.Name, disk)
			}
		}
		for _, pkg := range node.Packages {
			if !packagePattern.MatchString(pkg) {
				return fmt.Errorf("profile %q node %q: invalid package %q", p.Name, node.Name, pkg)
			}
		}
		for _, file := range node.Files {
			if !strings.HasPrefix(file.Path, "/") || strings.ContainsAny(file.Path, "\n\r") {
				return fmt.Errorf("profile %q node %q: invalid file path %q", p.Name, node.Name, file.Path)
			}
		}
		for _, command := range node.RunCmd {
			if strings.ContainsAny(command, "\n\r") {
				return fmt.Errorf("profile %q node %q: runcmd entries must be single-line", p.Name, node.Name)
			}
		}
		for _, nic := range node.NICs {
			if !namePattern.MatchString(nic.Network) {
				return fmt.Errorf("profile %q node %q: invalid network %q", p.Name, node.Name, nic.Network)
			}
			if nic.MAC != "" {
				if !macPattern.MatchString(nic.MAC) {
					return fmt.Errorf("profile %q node %q: invalid MAC %q", p.Name, node.Name, nic.MAC)
				}
				if seenMACs[strings.ToLower(nic.MAC)] {
					return fmt.Errorf("profile %q: duplicate MAC %q", p.Name, nic.MAC)
				}
				seenMACs[strings.ToLower(nic.MAC)] = true
			}
			if nic.IP != "" {
				if _, _, err := parseCIDR(nic.IP); err != nil {
					return fmt.Errorf("profile %q node %q: invalid IP %q (use IPv4 CIDR)", p.Name, node.Name, nic.IP)
				}
			}
			if nic.Gateway != "" {
				if gateway := net.ParseIP(strings.TrimSpace(nic.Gateway)); gateway == nil || gateway.To4() == nil {
					return fmt.Errorf("profile %q node %q: invalid gateway %q", p.Name, node.Name, nic.Gateway)
				}
			}
			for _, dns := range nic.DNS {
				if server := net.ParseIP(strings.TrimSpace(dns)); server == nil || server.To4() == nil {
					return fmt.Errorf("profile %q node %q: invalid DNS server %q", p.Name, node.Name, dns)
				}
			}
			if nic.IP != "" && p.Network.Name != "" && nic.Network == p.Network.Name && !p.Network.DHCP {
				if err := validateAddressInSubnet(nic.IP, p.Network.Subnet); err != nil {
					return fmt.Errorf("profile %q node %q: %w", p.Name, node.Name, err)
				}
			}
			if nic.Network == p.Network.Name && p.Network.Name != "" && !p.Network.DHCP && nic.IP == "" {
				return fmt.Errorf("profile %q node %q: network %q has DHCP disabled; set a static ip", p.Name, node.Name, nic.Network)
			}
		}
	}
	return nil
}

func validateAddressInSubnet(address, subnet string) error {
	ip, _, err := parseCIDR(address)
	if err != nil {
		return err
	}
	_, ipnet, err := parseCIDR(subnet)
	if err != nil {
		return err
	}
	if !ipnet.Contains(ip) {
		return fmt.Errorf("address %s is outside subnet %s", address, subnet)
	}
	return nil
}

// LoadAll loads embedded profiles, then user profiles from
// ~/.config/kdeploy/labs. A user profile with the same name replaces the
// embedded one.
func LoadAll() (map[string]Profile, error) {
	profiles := map[string]Profile{}

	entries, err := embeddedProfiles.ReadDir("profiles")
	if err != nil {
		return nil, fmt.Errorf("read embedded profiles: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := embeddedProfiles.ReadFile("profiles/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read embedded profile %s: %w", entry.Name(), err)
		}
		profile, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("embedded profile %s: %w", entry.Name(), err)
		}
		profiles[profile.Name] = profile
	}

	userDir, err := UserProfileDir()
	if err == nil {
		paths, _ := filepath.Glob(filepath.Join(userDir, "*.yaml"))
		ymlPaths, _ := filepath.Glob(filepath.Join(userDir, "*.yml"))
		for _, path := range append(paths, ymlPaths...) {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read profile %s: %w", path, err)
			}
			profile, err := Parse(data)
			if err != nil {
				return nil, fmt.Errorf("profile %s: %w", path, err)
			}
			profiles[profile.Name] = profile
		}
	}
	return profiles, nil
}

// Parse decodes and validates a single YAML profile.
func Parse(data []byte) (Profile, error) {
	var profile Profile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&profile); err != nil {
		return Profile{}, fmt.Errorf("decode yaml: %w", err)
	}
	profile.applyDefaults()
	if err := profile.Validate(); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

// Names returns profile names in stable order.
func Names(profiles map[string]Profile) []string {
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// UserProfileDir returns ~/.config/kdeploy/labs.
func UserProfileDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	return filepath.Join(dir, "kdeploy", "labs"), nil
}
