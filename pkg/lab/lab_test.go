package lab

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hazembook/kdeploy/pkg/detect"
)

func TestLoadAllEmbeddedProfiles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	profiles, err := LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rhcsa-ch01", "prolug-lac", "prolug-automation", "prolug-k8s"} {
		if _, ok := profiles[name]; !ok {
			t.Errorf("embedded profile %q missing", name)
		}
	}
	rhcsa := profiles["rhcsa-ch01"]
	if len(rhcsa.Nodes) != 2 {
		t.Fatalf("rhcsa-ch01 nodes = %d, want 2", len(rhcsa.Nodes))
	}
	if got := len(rhcsa.Nodes[1].Disks); got != 6 {
		t.Errorf("server2 disks = %d, want 6", got)
	}
	if rhcsa.Nodes[0].NICs[1].IP != "192.168.0.110/24" {
		t.Errorf("server1 lab IP = %q", rhcsa.Nodes[0].NICs[1].IP)
	}
}

func TestParseRejectsUnknownField(t *testing.T) {
	data := []byte(`version: 1
name: demo
bogus: true
nodes:
  - name: node1
    image: rocky9
`)
	if _, err := Parse(data); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestValidateRejectsDisabledDHCPWithoutIP(t *testing.T) {
	profile := Profile{
		Version: 1,
		Name:    "demo",
		Network: Network{
			Name:    "lab",
			Mode:    "nat",
			Subnet:  "192.168.0.0/24",
			Gateway: "192.168.0.1",
		},
		Nodes: []Node{{
			Name:  "node1",
			Image: "rocky9",
			NICs:  []NIC{{Network: "lab"}},
		}},
	}
	profile.applyDefaults()
	if err := profile.Validate(); err == nil {
		t.Fatal("static network without an IP accepted")
	}
}

func TestValidateRejectsMalformedAddresses(t *testing.T) {
	for _, nic := range []NIC{
		{Network: "default", IP: "999.1.1.1/24"},
		{Network: "default", IP: "192.168.0.10/24", Gateway: "bad"},
		{Network: "default", IP: "192.168.0.10/24", DNS: []string{"bad"}},
	} {
		profile := Profile{
			Version: 1,
			Name:    "demo",
			Nodes:   []Node{{Name: "node1", Image: "rocky9", NICs: []NIC{nic}}},
		}
		profile.applyDefaults()
		if err := profile.Validate(); err == nil {
			t.Errorf("profile with NIC %+v accepted", nic)
		}
	}
}

func TestValidateRejectsIPOutsideSubnet(t *testing.T) {
	profile := Profile{
		Version: 1,
		Name:    "demo",
		Network: Network{
			Name:    "lab",
			Mode:    "nat",
			Subnet:  "192.168.0.0/24",
			Gateway: "192.168.0.1",
		},
		Nodes: []Node{{
			Name:  "node1",
			Image: "rocky9",
			NICs:  []NIC{{Network: "lab", IP: "192.168.1.10/24"}},
		}},
	}
	profile.applyDefaults()
	if err := profile.Validate(); err == nil {
		t.Fatal("out-of-subnet IP accepted")
	}
}

func TestResolveRHCSA(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	profiles, err := LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	images := []detect.ScannedImage{{
		Path:     "/images/Rocky-9-GenericCloud-Base.latest.x86_64.qcow2",
		Filename: "Rocky-9-GenericCloud-Base.latest.x86_64.qcow2",
		OS:       detect.DetectOS("Rocky-9-GenericCloud-Base.latest.x86_64.qcow2"),
	}}
	resolved, err := Resolve(profiles["rhcsa-ch01"], images, "/storage")
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Nodes) != 2 {
		t.Fatalf("nodes = %d", len(resolved.Nodes))
	}
	server1 := resolved.Nodes[0]
	if got := server1.PrimaryIP(); got != "192.168.0.110" {
		t.Errorf("server1 primary IP = %q", got)
	}
	if len(server1.NICs) != 2 {
		t.Fatalf("server1 NICs = %d", len(server1.NICs))
	}
	if server1.NICs[1].MAC != "52:54:00:16:01:13" {
		t.Errorf("server1 lab MAC = %q", server1.NICs[1].MAC)
	}
	if server1.NICs[0].MAC == "" {
		t.Error("default NIC has no generated MAC")
	}
	server2 := resolved.Nodes[1]
	if len(server2.DataDisks) != 5 {
		t.Fatalf("server2 data disks = %d, want 5", len(server2.DataDisks))
	}
	if got := server2.DataDiskSizes; len(got) != 5 || got[4] != "5G" {
		t.Errorf("server2 data disk sizes = %v", got)
	}
	if got := filepath.Base(server2.DataDisks[0]); got != "server2-data1.qcow2" {
		t.Errorf("server2 first data disk = %q", got)
	}
	interfaces := server2.Interfaces()
	if len(interfaces) != 2 || !interfaces[0].DHCP || interfaces[1].DHCP {
		t.Errorf("server2 interfaces = %+v", interfaces)
	}
}

func TestFindImage(t *testing.T) {
	images := []detect.ScannedImage{
		{Path: "/images/Rocky-9.qcow2", Filename: "Rocky-9.qcow2", OS: detect.DetectOS("Rocky-9.qcow2")},
		{Path: "/images/ubuntu.img", Filename: "ubuntu.img", OS: detect.DetectOS("ubuntu.img")},
	}
	if got, err := FindImage(images, "rocky9"); err != nil || got.Filename != "Rocky-9.qcow2" {
		t.Errorf("FindImage(rocky9) = %+v, %v", got, err)
	}
	if got, err := FindImage(images, "ubuntu"); err != nil || got.Filename != "ubuntu.img" {
		t.Errorf("FindImage(ubuntu) = %+v, %v", got, err)
	}
	if _, err := FindImage(images, "debian12"); err == nil {
		t.Error("missing image accepted")
	}
	if _, err := FindImage(images, "/does/not/exist.qcow2"); err == nil {
		t.Error("missing absolute image accepted")
	}
}

func TestStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	state := &State{
		Name:           "rhcsa-ch01",
		Network:        "rhcsa-lab",
		NetworkCreated: true,
		StoragePath:    "/storage",
		Nodes:          []StateNode{{Name: "server1", IP: "192.168.0.110", Disks: []string{"/storage/server1.qcow2"}}},
	}
	if err := SaveState(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadState("rhcsa-ch01")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Network != "rhcsa-lab" || len(loaded.Nodes) != 1 {
		t.Errorf("loaded state = %+v", loaded)
	}
	states, err := ListStates()
	if err != nil || len(states) != 1 {
		t.Errorf("ListStates = %+v, %v", states, err)
	}
	if err := DeleteState("rhcsa-ch01"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState("rhcsa-ch01"); !os.IsNotExist(err) {
		t.Errorf("state still exists: %v", err)
	}
}
