package iso

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// InterfaceConfig describes one cloud-init network interface. Matching is by
// MAC address so the guest can use any predictable device name.
type InterfaceConfig struct {
	MAC     string
	DHCP    bool
	Address string // CIDR, used when DHCP is false
	Gateway string
	DNS     []string
}

// File is a cloud-init write_files entry.
type File struct {
	Path        string
	Content     string
	Permissions string
}

type CloudInitData struct {
	Hostname     string
	InstanceID   string
	SSHPublicKey string
	PasswordHash string
	Username     string
	Packages     []string
	Interfaces   []InterfaceConfig
	Files        []File
	RunCmd       []string
}

// RenderNetworkConfig renders a cloud-init v2 network-config matched by MAC.
func RenderNetworkConfig(interfaces []InterfaceConfig) (string, error) {
	if len(interfaces) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("version: 2\nethernets:\n")
	for i, iface := range interfaces {
		if strings.TrimSpace(iface.MAC) == "" {
			return "", fmt.Errorf("interface %d has no MAC address", i+1)
		}
		name := fmt.Sprintf("eth%d", i)
		fmt.Fprintf(&b, "  %s:\n", name)
		b.WriteString("    match:\n")
		fmt.Fprintf(&b, "      macaddress: %q\n", strings.ToLower(iface.MAC))
		fmt.Fprintf(&b, "    set-name: %s\n", name)
		if iface.DHCP {
			b.WriteString("    dhcp4: true\n")
			continue
		}
		b.WriteString("    dhcp4: false\n")
		if strings.TrimSpace(iface.Address) != "" {
			b.WriteString("    addresses:\n")
			fmt.Fprintf(&b, "      - %s\n", strings.TrimSpace(iface.Address))
		}
		if strings.TrimSpace(iface.Gateway) != "" {
			b.WriteString("    routes:\n")
			b.WriteString("      - to: default\n")
			fmt.Fprintf(&b, "        via: %s\n", strings.TrimSpace(iface.Gateway))
		}
		if len(iface.DNS) > 0 {
			b.WriteString("    nameservers:\n      addresses:\n")
			for _, dns := range iface.DNS {
				fmt.Fprintf(&b, "        - %s\n", strings.TrimSpace(dns))
			}
		}
	}
	return b.String(), nil
}

func renderFiles(files []File) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("write_files:\n")
	for _, file := range files {
		fmt.Fprintf(&b, "  - path: %s\n", file.Path)
		if file.Permissions != "" {
			fmt.Fprintf(&b, "    permissions: %q\n", file.Permissions)
		}
		if file.Content == "" {
			b.WriteString("    content: \"\"\n")
			continue
		}
		b.WriteString("    content: |\n")
		for _, line := range strings.Split(strings.TrimSuffix(file.Content, "\n"), "\n") {
			fmt.Fprintf(&b, "      %s\n", line)
		}
	}
	return b.String()
}

func renderRunCmd(commands []string) string {
	if len(commands) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("runcmd:\n")
	for _, command := range commands {
		fmt.Fprintf(&b, "  - %s\n", strconv.Quote(command))
	}
	return b.String()
}

func GenerateSeedISO(data *CloudInitData, outputPath string, useSudo bool) error {
	workDir, err := os.MkdirTemp("", "kdeploy-cloudinit-*")
	if err != nil {
		return fmt.Errorf("mktemp: %w", err)
	}
	defer os.RemoveAll(workDir)

	userData := fmt.Sprintf(`#cloud-config
disable_root: false
users:
  - name: root
    ssh_authorized_keys:
      - %s
  - name: %s
    groups: [ wheel ]
    sudo: [ "ALL=(ALL) NOPASSWD:ALL" ]
    lock_passwd: false
    passwd: %s
    shell: /bin/bash
    ssh_authorized_keys:
      - %s
ssh_pwauth: false
preserve_hostname: false
timezone: UTC
hostname: %s
`, data.SSHPublicKey, data.Username, data.PasswordHash,
		data.SSHPublicKey, data.Hostname)

	if len(data.Packages) > 0 {
		userData += "packages:\n"
		for _, pkg := range data.Packages {
			userData += fmt.Sprintf("  - %s\n", pkg)
		}
	}
	userData += renderFiles(data.Files)
	userData += renderRunCmd(data.RunCmd)

	metaData := fmt.Sprintf(`instance-id: %s
local-hostname: %s
`, data.InstanceID, data.Hostname)

	udPath := workDir + "/user-data"
	mdPath := workDir + "/meta-data"
	if err := os.WriteFile(udPath, []byte(userData), 0644); err != nil {
		return fmt.Errorf("write user-data: %w", err)
	}
	if err := os.WriteFile(mdPath, []byte(metaData), 0644); err != nil {
		return fmt.Errorf("write meta-data: %w", err)
	}

	args := []string{"cloud-localds"}
	if len(data.Interfaces) > 0 {
		networkConfig, err := RenderNetworkConfig(data.Interfaces)
		if err != nil {
			return fmt.Errorf("network-config: %w", err)
		}
		netPath := workDir + "/network-config"
		if err := os.WriteFile(netPath, []byte(networkConfig), 0644); err != nil {
			return fmt.Errorf("write network-config: %w", err)
		}
		args = append(args, "-N", netPath)
	}
	args = append(args, outputPath, udPath, mdPath)

	cmd := exec.Command(args[0], args[1:]...)
	if useSudo {
		cmd = exec.Command("sudo", args...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cloud-localds failed: %w\n%s", err, out)
	}
	return nil
}
