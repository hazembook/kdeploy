package windows

import (
	"strings"
	"testing"
)

func TestRenderSSHInstallScript(t *testing.T) {
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey hazem@cachybook"
	script, err := RenderSSHInstallScript(key)
	if err != nil {
		t.Fatalf("RenderSSHInstallScript: %v", err)
	}
	for _, want := range []string{
		key,
		OpenSSHMSIName,
		"ADDLOCAL=Server",
		"OpenSSH.Server~~~~0.0.1.0",
		"administrators_authorized_keys",
		"/inheritance:r",
		SSHReadyMarker,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("SSH install script missing %q", want)
		}
	}
	if strings.Contains(script, "__KEY__") {
		t.Error("SSH install script left key placeholder")
	}
	for _, bad := range []string{"", "ssh-ed25519 AAAA\nssh-ed25519 BBBB", "not-a-key"} {
		if _, err := RenderSSHInstallScript(bad); err == nil {
			t.Errorf("accepted invalid SSH key %q", bad)
		}
	}
}
