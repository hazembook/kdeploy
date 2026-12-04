package hypervisor

import (
	"strings"
	"testing"
)

func TestNetworkXMLNATWithReservations(t *testing.T) {
	xmlText, err := NetworkXML(NetworkSpec{
		Name:    "rhcsa-lab",
		Mode:    "nat",
		Subnet:  "192.168.0.0/24",
		Gateway: "192.168.0.1",
		DHCP:    true,
		Reservations: []DHCPReservation{
			{MAC: "52:54:00:16:01:13", IP: "192.168.0.110", Hostname: "server1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<name>rhcsa-lab</name>",
		`mode="nat"`,
		`address="192.168.0.1"`,
		`netmask="255.255.255.0"`,
		`start="192.168.0.100"`,
		`end="192.168.0.254"`,
		`mac="52:54:00:16:01:13"`,
		`ip="192.168.0.110"`,
	} {
		if !strings.Contains(xmlText, want) {
			t.Errorf("network xml missing %q:\n%s", want, xmlText)
		}
	}
}

func TestNetworkXMLIsolatedWithoutDHCP(t *testing.T) {
	xmlText, err := NetworkXML(NetworkSpec{
		Name:    "private",
		Mode:    "isolated",
		Subnet:  "192.168.56.0/24",
		Gateway: "192.168.56.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(xmlText, `mode="nat"`) {
		t.Errorf("isolated network has a forward mode:\n%s", xmlText)
	}
	if strings.Contains(xmlText, "<dhcp>") {
		t.Errorf("isolated network has DHCP:\n%s", xmlText)
	}
}

func TestValidateNetworkSpec(t *testing.T) {
	valid := NetworkSpec{
		Name:    "lab",
		Mode:    "nat",
		Subnet:  "10.10.0.0/24",
		Gateway: "10.10.0.1",
		DHCP:    true,
		Reservations: []DHCPReservation{
			{MAC: "52:54:00:00:00:01", IP: "10.10.0.10"},
		},
	}
	if err := ValidateNetworkSpec(valid); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}

	tests := []struct {
		name string
		spec NetworkSpec
	}{
		{"bad mode", NetworkSpec{Name: "lab", Mode: "bridge", Subnet: "10.10.0.0/24", Gateway: "10.10.0.1"}},
		{"gateway outside", NetworkSpec{Name: "lab", Subnet: "10.10.0.0/24", Gateway: "10.10.1.1"}},
		{"bad subnet", NetworkSpec{Name: "lab", Subnet: "nope", Gateway: "10.10.0.1"}},
		{"reservation without dhcp", NetworkSpec{Name: "lab", Subnet: "10.10.0.0/24", Gateway: "10.10.0.1", Reservations: valid.Reservations}},
		{"duplicate mac", NetworkSpec{Name: "lab", Subnet: "10.10.0.0/24", Gateway: "10.10.0.1", DHCP: true, Reservations: []DHCPReservation{
			{MAC: "52:54:00:00:00:01", IP: "10.10.0.10"},
			{MAC: "52:54:00:00:00:01", IP: "10.10.0.11"},
		}}},
		{"reservation outside", NetworkSpec{Name: "lab", Subnet: "10.10.0.0/24", Gateway: "10.10.0.1", DHCP: true, Reservations: []DHCPReservation{
			{MAC: "52:54:00:00:00:01", IP: "10.10.1.10"},
		}}},
	}
	for _, tt := range tests {
		if err := ValidateNetworkSpec(tt.spec); err == nil {
			t.Errorf("%s: invalid spec accepted", tt.name)
		}
	}
}

func TestDiskSpecArg(t *testing.T) {
	if got := (DiskSpec{Path: "/tmp/a.qcow2"}).arg(); got != "path=/tmp/a.qcow2,format=qcow2,bus=virtio" {
		t.Errorf("disk arg = %q", got)
	}
	if got := (DiskSpec{Path: "/tmp/seed.iso", Device: "cdrom"}).arg(); got != "path=/tmp/seed.iso,device=cdrom" {
		t.Errorf("cdrom arg = %q", got)
	}
}

func TestNICSpecArg(t *testing.T) {
	if got := (NICSpec{Network: "default"}).arg(); got != "network=default,model=virtio" {
		t.Errorf("nic arg = %q", got)
	}
	if got := (NICSpec{Network: "lab", MAC: "52:54:00:16:01:13"}).arg(); got != "network=lab,mac=52:54:00:16:01:13,model=virtio" {
		t.Errorf("nic arg = %q", got)
	}
}
