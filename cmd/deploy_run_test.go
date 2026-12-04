package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPubKey(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath+".pub", []byte("ssh-ed25519 AAAA test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readPubKey(keyPath); got != "ssh-ed25519 AAAA test" {
		t.Fatalf("readPubKey = %q", got)
	}
	if got := readPubKey(filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("missing key = %q", got)
	}
}

func TestParseNIC(t *testing.T) {
	nic := parseNIC("lab,mac=52:54:00:16:01:13")
	if nic.Network != "lab" || nic.MAC != "52:54:00:16:01:13" {
		t.Errorf("parseNIC = %+v", nic)
	}
	nic = parseNIC("default")
	if nic.Network != "default" || nic.MAC != "" {
		t.Errorf("parseNIC = %+v", nic)
	}
}

func TestBuildNICsAndInterfaces(t *testing.T) {
	opts := DeployOptions{
		Name:     "demo",
		Networks: []string{"default", "lab,mac=52:54:00:16:01:13"},
		IP:       "192.168.0.110/24",
		Gateway:  "192.168.0.1",
		DNS:      []string{"1.1.1.1"},
	}
	nics := buildNICs(opts)
	if len(nics) != 2 {
		t.Fatalf("NICs = %d", len(nics))
	}
	if nics[0].MAC == "" {
		t.Error("primary NIC has no generated MAC")
	}
	if nics[1].MAC != "52:54:00:16:01:13" {
		t.Errorf("lab MAC = %q", nics[1].MAC)
	}
	interfaces := deployInterfaces(nics, opts)
	if len(interfaces) != 2 {
		t.Fatalf("interfaces = %d", len(interfaces))
	}
	if interfaces[0].DHCP || interfaces[0].Address != "192.168.0.110/24" {
		t.Errorf("primary interface = %+v", interfaces[0])
	}
	if !interfaces[1].DHCP {
		t.Errorf("secondary interface = %+v", interfaces[1])
	}

	if got := deployInterfaces(buildNICs(DeployOptions{Name: "demo", Networks: []string{"default"}}), DeployOptions{Networks: []string{"default"}}); got != nil {
		t.Errorf("single DHCP NIC rendered network config: %+v", got)
	}
}
