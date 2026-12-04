package lab

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/hazembook/kdeploy/pkg/iso"
)

// Resolved is a profile with concrete images, MACs, IPs, and disk paths.
type Resolved struct {
	Profile     Profile
	ImagePath   string
	StoragePath string
	Network     hypervisor.NetworkSpec
	Nodes       []ResolvedNode
}

// ResolvedNode is one VM ready for virt-install.
type ResolvedNode struct {
	Name          string
	Image         detect.ScannedImage
	CPUs          string
	RAM           string
	PrimarySize   string
	DataDisks     []string
	DataDiskSizes []string
	NICs          []ResolvedNIC
	Packages      []string
	Files         []iso.File
	RunCmd        []string
}

// ResolvedNIC is one interface ready for virt-install and cloud-init.
type ResolvedNIC struct {
	Network string
	MAC     string
	IP      string
	Gateway string
	DNS     []string
}

// PrimaryIP returns the first static address, if any.
func (n ResolvedNode) PrimaryIP() string {
	for _, nic := range n.NICs {
		if nic.IP != "" {
			return stripCIDR(nic.IP)
		}
	}
	return ""
}

// Interfaces converts NICs to cloud-init network interfaces.
func (n ResolvedNode) Interfaces() []iso.InterfaceConfig {
	out := make([]iso.InterfaceConfig, 0, len(n.NICs))
	for _, nic := range n.NICs {
		out = append(out, iso.InterfaceConfig{
			MAC:     nic.MAC,
			DHCP:    nic.IP == "",
			Address: nic.IP,
			Gateway: nic.Gateway,
			DNS:     nic.DNS,
		})
	}
	return out
}

func parseCIDR(value string) (net.IP, *net.IPNet, error) {
	ip, ipnet, err := net.ParseCIDR(strings.TrimSpace(value))
	if err != nil || ip.To4() == nil {
		return nil, nil, fmt.Errorf("invalid IPv4 CIDR %q", value)
	}
	return ip, ipnet, nil
}

func stripCIDR(value string) string {
	if ip, _, err := net.ParseCIDR(strings.TrimSpace(value)); err == nil {
		return ip.String()
	}
	return strings.TrimSpace(value)
}

// FindImage resolves a profile image key against the scanned library. The key
// may be an OS variant (rocky9), a filename fragment, a filename, or a path.
func FindImage(images []detect.ScannedImage, key string) (detect.ScannedImage, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return detect.ScannedImage{}, fmt.Errorf("image is required")
	}
	for _, image := range images {
		if image.Path == key || image.Filename == key {
			return image, nil
		}
	}
	if filepath.IsAbs(key) || strings.ContainsAny(key, `/\`) {
		if _, err := os.Stat(key); err != nil {
			return detect.ScannedImage{}, fmt.Errorf("image %q: %w", key, err)
		}
		return detect.ScannedImage{
			Path:     key,
			Filename: filepath.Base(key),
			OS:       detect.DetectOS(key),
		}, nil
	}
	for _, image := range images {
		if strings.EqualFold(image.OS.OSVariant, key) {
			return image, nil
		}
	}
	lower := strings.ToLower(key)
	for _, image := range images {
		if strings.Contains(strings.ToLower(image.Filename), lower) {
			return image, nil
		}
	}
	available := make([]string, 0, len(images))
	for _, image := range images {
		available = append(available, image.Filename)
	}
	sort.Strings(available)
	return detect.ScannedImage{}, fmt.Errorf("no image matches %q; available: %s", key, strings.Join(available, ", "))
}

// Resolve turns a validated profile into a concrete execution plan.
func Resolve(profile Profile, images []detect.ScannedImage, storagePath string) (Resolved, error) {
	profile.applyDefaults()
	if err := profile.Validate(); err != nil {
		return Resolved{}, err
	}

	resolved := Resolved{
		Profile:     profile,
		StoragePath: storagePath,
	}
	if profile.Network.Name != "" {
		resolved.Network = hypervisor.NetworkSpec{
			Name:    profile.Network.Name,
			Mode:    profile.Network.Mode,
			Subnet:  profile.Network.Subnet,
			Gateway: profile.Network.Gateway,
			DHCP:    profile.Network.DHCP,
		}
		for _, reservation := range profile.Network.Reservations {
			resolved.Network.Reservations = append(resolved.Network.Reservations, hypervisor.DHCPReservation{
				MAC: reservation.MAC, IP: reservation.IP, Hostname: reservation.Hostname,
			})
		}
	}

	seenMACs := map[string]bool{}
	for _, node := range profile.Nodes {
		image, err := FindImage(images, node.Image)
		if err != nil {
			return Resolved{}, fmt.Errorf("node %q: %w", node.Name, err)
		}
		resolvedNode := ResolvedNode{
			Name:        node.Name,
			Image:       image,
			CPUs:        fmt.Sprintf("%d", node.CPUs),
			RAM:         fmt.Sprintf("%d", node.RAM),
			PrimarySize: node.Disks[0],
			Packages:    node.Packages,
			RunCmd:      node.RunCmd,
		}
		for _, file := range node.Files {
			resolvedNode.Files = append(resolvedNode.Files, iso.File{
				Path: file.Path, Content: file.Content, Permissions: file.Permissions,
			})
		}
		for i, size := range node.Disks[1:] {
			resolvedNode.DataDisks = append(resolvedNode.DataDisks, filepath.Join(
				storagePath, fmt.Sprintf("%s-data%d.qcow2", node.Name, i+1),
			))
			resolvedNode.DataDiskSizes = append(resolvedNode.DataDiskSizes, size)
		}
		for i, nic := range node.NICs {
			mac := nic.MAC
			if mac == "" {
				mac = hypervisor.DeterministicMAC(profile.Name, node.Name, nic.Network, fmt.Sprintf("%d", i))
			}
			if seenMACs[strings.ToLower(mac)] {
				return Resolved{}, fmt.Errorf("node %q: generated duplicate MAC %s", node.Name, mac)
			}
			seenMACs[strings.ToLower(mac)] = true
			resolvedNode.NICs = append(resolvedNode.NICs, ResolvedNIC{
				Network: nic.Network,
				MAC:     mac,
				IP:      nic.IP,
				Gateway: nic.Gateway,
				DNS:     nic.DNS,
			})
		}
		resolved.Nodes = append(resolved.Nodes, resolvedNode)
	}
	return resolved, nil
}
