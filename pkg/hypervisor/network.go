package hypervisor

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// NetworkSpec describes a libvirt virtual network owned by a lab.
type NetworkSpec struct {
	Name         string
	Mode         string // nat (default) or isolated
	Subnet       string // IPv4 CIDR, for example 192.168.0.0/24
	Gateway      string
	DHCP         bool
	Reservations []DHCPReservation
}

// DHCPReservation pins a MAC address to a fixed IPv4 address.
type DHCPReservation struct {
	MAC      string
	IP       string
	Hostname string
}

type networkXML struct {
	XMLName xml.Name    `xml:"network"`
	Name    string      `xml:"name"`
	Forward *forwardXML `xml:"forward,omitempty"`
	IP      ipXML       `xml:"ip"`
}

type forwardXML struct {
	Mode string `xml:"mode,attr"`
}

type ipXML struct {
	Address string   `xml:"address,attr"`
	Netmask string   `xml:"netmask,attr"`
	DHCP    *dhcpXML `xml:"dhcp,omitempty"`
}

type dhcpXML struct {
	Range *rangeXML `xml:"range,omitempty"`
	Hosts []hostXML `xml:"host"`
}

type rangeXML struct {
	Start string `xml:"start,attr"`
	End   string `xml:"end,attr"`
}

type hostXML struct {
	MAC  string `xml:"mac,attr"`
	Name string `xml:"name,attr,omitempty"`
	IP   string `xml:"ip,attr"`
}

var (
	netNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	netMACPattern  = regexp.MustCompile(`^[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}$`)
	bridgeRe       = regexp.MustCompile(`<bridge name='([^']+)'`)
)

// ValidateNetworkSpec checks everything required to render a libvirt network.
func ValidateNetworkSpec(spec NetworkSpec) error {
	if !netNamePattern.MatchString(spec.Name) {
		return fmt.Errorf("invalid network name %q", spec.Name)
	}
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = "nat"
	}
	if mode != "nat" && mode != "isolated" {
		return fmt.Errorf("invalid network mode %q: use nat or isolated", spec.Mode)
	}
	ip, ipnet, err := net.ParseCIDR(strings.TrimSpace(spec.Subnet))
	if err != nil || ip.To4() == nil {
		return fmt.Errorf("invalid network subnet %q: use an IPv4 CIDR such as 192.168.0.0/24", spec.Subnet)
	}
	gateway := net.ParseIP(strings.TrimSpace(spec.Gateway))
	if gateway == nil || gateway.To4() == nil {
		return fmt.Errorf("invalid network gateway %q", spec.Gateway)
	}
	if !ipnet.Contains(gateway) {
		return fmt.Errorf("gateway %s is outside subnet %s", spec.Gateway, spec.Subnet)
	}
	network := binary.BigEndian.Uint32(ipnet.IP.To4())
	broadcast := network | (1<<(32-maskBits(ipnet.Mask)) - 1)
	gw := binary.BigEndian.Uint32(gateway.To4())
	if gw == network || gw == broadcast {
		return fmt.Errorf("gateway %s cannot be the network or broadcast address", spec.Gateway)
	}
	if !spec.DHCP && len(spec.Reservations) > 0 {
		return fmt.Errorf("network %q has DHCP reservations but DHCP is disabled", spec.Name)
	}

	seenMAC := map[string]bool{}
	seenIP := map[string]bool{}
	for _, reservation := range spec.Reservations {
		if !netMACPattern.MatchString(reservation.MAC) {
			return fmt.Errorf("invalid DHCP reservation MAC %q", reservation.MAC)
		}
		if seenMAC[strings.ToLower(reservation.MAC)] {
			return fmt.Errorf("duplicate DHCP reservation MAC %q", reservation.MAC)
		}
		seenMAC[strings.ToLower(reservation.MAC)] = true
		ip := net.ParseIP(strings.TrimSpace(reservation.IP))
		if ip == nil || ip.To4() == nil || !ipnet.Contains(ip) {
			return fmt.Errorf("DHCP reservation IP %q is outside subnet %s", reservation.IP, spec.Subnet)
		}
		if seenIP[ip.String()] {
			return fmt.Errorf("duplicate DHCP reservation IP %q", reservation.IP)
		}
		seenIP[ip.String()] = true
	}
	return nil
}

func maskBits(mask net.IPMask) int {
	ones, bits := mask.Size()
	if bits != 32 {
		return 32
	}
	return ones
}

// NetworkXML renders the libvirt network definition.
func NetworkXML(spec NetworkSpec) (string, error) {
	if err := ValidateNetworkSpec(spec); err != nil {
		return "", err
	}
	_, ipnet, _ := net.ParseCIDR(strings.TrimSpace(spec.Subnet))
	network := binary.BigEndian.Uint32(ipnet.IP.To4())
	ones := maskBits(ipnet.Mask)
	broadcast := network | (1<<(32-ones) - 1)

	def := networkXML{
		Name: spec.Name,
		IP: ipXML{
			Address: strings.TrimSpace(spec.Gateway),
			Netmask: net.IP(ipnet.Mask).String(),
		},
	}
	if strings.EqualFold(strings.TrimSpace(spec.Mode), "nat") || strings.TrimSpace(spec.Mode) == "" {
		def.Forward = &forwardXML{Mode: "nat"}
	}
	if spec.DHCP {
		start := network + 100
		end := broadcast - 1
		if start >= broadcast || start > end {
			start = network + 2
		}
		if start > end {
			return "", fmt.Errorf("subnet %s is too small for DHCP", spec.Subnet)
		}
		dhcp := &dhcpXML{
			Range: &rangeXML{
				Start: uint32ToIPv4(start),
				End:   uint32ToIPv4(end),
			},
		}
		for _, reservation := range spec.Reservations {
			dhcp.Hosts = append(dhcp.Hosts, hostXML{
				MAC:  strings.ToLower(reservation.MAC),
				Name: reservation.Hostname,
				IP:   reservation.IP,
			})
		}
		def.IP.DHCP = dhcp
	}

	out, err := xml.MarshalIndent(def, "", "  ")
	if err != nil {
		return "", fmt.Errorf("render network xml: %w", err)
	}
	return string(out) + "\n", nil
}

func uint32ToIPv4(value uint32) string {
	ip := make(net.IP, net.IPv4len)
	binary.BigEndian.PutUint32(ip, value)
	return ip.String()
}

// DeterministicMAC derives a stable locally administered MAC address from its
// parts. The 52:54:00 prefix keeps it in the QEMU/KVM range.
func DeterministicMAC(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return fmt.Sprintf("52:54:00:%02x:%02x:%02x", sum[0], sum[1], sum[2])
}

func virshCmd(useSudo bool, args ...string) *exec.Cmd {
	if useSudo {
		return exec.Command("sudo", append([]string{"virsh"}, args...)...)
	}
	return exec.Command("virsh", args...)
}

func runVirsh(useSudo bool, args ...string) ([]byte, error) {
	return virshCmd(useSudo, args...).Output()
}

// NetworkExists reports whether a libvirt network is defined.
func NetworkExists(name string, useSudo bool) bool {
	_, err := runVirsh(useSudo, "net-info", name)
	return err == nil
}

// NetworkActive reports whether a libvirt network is running.
func NetworkActive(name string, useSudo bool) bool {
	out, err := runVirsh(useSudo, "net-info", name)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "Active:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Active:")) == "yes"
		}
	}
	return false
}

// NetworkBridge returns the host bridge name for a running libvirt network.
func NetworkBridge(name string, useSudo bool) (string, error) {
	out, err := runVirsh(useSudo, "net-dumpxml", name)
	if err != nil {
		return "", fmt.Errorf("virsh net-dumpxml %s: %w", name, err)
	}
	match := bridgeRe.FindStringSubmatch(string(out))
	if len(match) < 2 {
		return "", fmt.Errorf("network %q has no bridge", name)
	}
	return match[1], nil
}

// EnsureNetwork defines and starts a network if needed. It returns true when
// the network was created by this call and false when an existing one was
// adopted.
func EnsureNetwork(spec NetworkSpec, useSudo bool) (bool, error) {
	if NetworkExists(spec.Name, useSudo) {
		if !NetworkActive(spec.Name, useSudo) {
			if out, err := runVirsh(useSudo, "net-start", spec.Name); err != nil {
				return false, fmt.Errorf("virsh net-start %s: %w\n%s", spec.Name, err, out)
			}
		}
		_, _ = runVirsh(useSudo, "net-autostart", spec.Name)
		return false, nil
	}

	xmlText, err := NetworkXML(spec)
	if err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp("", "kdeploy-network-*")
	if err != nil {
		return false, fmt.Errorf("mktemp: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, spec.Name+".xml")
	if err := os.WriteFile(path, []byte(xmlText), 0600); err != nil {
		return false, fmt.Errorf("write network xml: %w", err)
	}
	if out, err := runVirsh(useSudo, "net-define", path); err != nil {
		return false, fmt.Errorf("virsh net-define: %w\n%s", err, out)
	}
	if out, err := runVirsh(useSudo, "net-start", spec.Name); err != nil {
		_, _ = runVirsh(useSudo, "net-undefine", spec.Name)
		return false, fmt.Errorf("virsh net-start %s: %w\n%s", spec.Name, err, out)
	}
	_, _ = runVirsh(useSudo, "net-autostart", spec.Name)
	return true, nil
}

// UndefineNetwork stops and removes a libvirt network.
func UndefineNetwork(name string, useSudo bool) error {
	if !NetworkExists(name, useSudo) {
		return nil
	}
	_, _ = runVirsh(useSudo, "net-destroy", name)
	out, err := runVirsh(useSudo, "net-undefine", name)
	if err != nil {
		return fmt.Errorf("virsh net-undefine %s: %w\n%s", name, err, out)
	}
	return nil
}
