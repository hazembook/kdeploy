package iso

import "testing"

func TestRenderNetworkConfigStaticAndDHCP(t *testing.T) {
	got, err := RenderNetworkConfig([]InterfaceConfig{
		{MAC: "52:54:00:AA:BB:CC", DHCP: true},
		{
			MAC:     "52:54:00:11:22:33",
			Address: "192.168.0.110/24",
			Gateway: "192.168.0.1",
			DNS:     []string{"1.1.1.1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `version: 2
ethernets:
  eth0:
    match:
      macaddress: "52:54:00:aa:bb:cc"
    set-name: eth0
    dhcp4: true
  eth1:
    match:
      macaddress: "52:54:00:11:22:33"
    set-name: eth1
    dhcp4: false
    addresses:
      - 192.168.0.110/24
    routes:
      - to: default
        via: 192.168.0.1
    nameservers:
      addresses:
        - 1.1.1.1
`
	if got != want {
		t.Errorf("network config mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderNetworkConfigEmpty(t *testing.T) {
	got, err := RenderNetworkConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Errorf("expected empty network config, got %q", got)
	}
}

func TestRenderNetworkConfigRequiresMAC(t *testing.T) {
	if _, err := RenderNetworkConfig([]InterfaceConfig{{DHCP: true}}); err == nil {
		t.Fatal("interface without MAC accepted")
	}
}

func TestRenderFiles(t *testing.T) {
	got := renderFiles([]File{{
		Path:        "/etc/motd",
		Permissions: "0644",
		Content:     "hello\nworld\n",
	}})
	want := `write_files:
  - path: /etc/motd
    permissions: "0644"
    content: |
      hello
      world
`
	if got != want {
		t.Errorf("files mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderRunCmd(t *testing.T) {
	got := renderRunCmd([]string{"systemctl enable --now sshd"})
	want := "runcmd:\n  - \"systemctl enable --now sshd\"\n"
	if got != want {
		t.Errorf("runcmd mismatch\n got:\n%s\nwant:\n%s", got, want)
	}
}
