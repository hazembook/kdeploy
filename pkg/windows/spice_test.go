package windows

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureSpiceGuestToolsFindsCachedInstaller(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SpiceGuestToolsName)
	if err := os.WriteFile(path, []byte("MZ"+strings.Repeat("x", 1<<16)), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := EnsureSpiceGuestTools(SpiceToolsOptions{
		CacheDir:  filepath.Join(t.TempDir(), "cache"),
		ExtraDirs: []string{dir},
		Client:    &http.Client{},
	})
	if err != nil {
		t.Fatalf("EnsureSpiceGuestTools: %v", err)
	}
	if got != path {
		t.Fatalf("got %q, want %q", got, path)
	}
}

func TestEnsureSpiceGuestToolsDownloadsWhenMissing(t *testing.T) {
	payload := "MZ" + strings.Repeat("y", 1<<16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()
	cache := filepath.Join(t.TempDir(), "cache")
	got, err := EnsureSpiceGuestTools(SpiceToolsOptions{
		CacheDir: cache,
		URL:      srv.URL,
	})
	if err != nil {
		t.Fatalf("EnsureSpiceGuestTools: %v", err)
	}
	if got != filepath.Join(cache, SpiceGuestToolsName) {
		t.Fatalf("got %q", got)
	}
	data, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != payload {
		t.Fatal("downloaded content mismatch")
	}
}

func TestSpiceInstallScriptHasWingetAndMSIFallback(t *testing.T) {
	for _, want := range []string{
		"Spice.VDAgent",
		"Spice.SpiceWebDAVd",
		SpiceVDAgentMSIName,
		SpiceWebDAVdMSIName,
		"Start-Service -Name spice-agent,vdagent",
	} {
		if !strings.Contains(SpiceInstallScript, want) {
			t.Errorf("SPICE install script missing %q", want)
		}
	}
	if strings.Contains(SpiceInstallScript, "spice-guest-tools-latest.exe") {
		t.Error("SPICE install script still uses prompt-prone NSIS fallback")
	}
}

func TestFirstLogonCommandPresent(t *testing.T) {
	for _, v := range []Version{Version10, Version11, Version7} {
		cfg, err := NewConfig(v, "vm", "alice", "secret", "")
		if err != nil {
			t.Fatal(err)
		}
		out, err := RenderUnattend(cfg)
		if err != nil {
			t.Fatal(err)
		}
		text := string(out)
		if !strings.Contains(text, "<FirstLogonCommands>") || !strings.Contains(text, "install-spice-tools.ps1") {
			t.Errorf("%s answer file missing SPICE first-logon command", v)
		}
		if !strings.Contains(text, "install-virtiofs.ps1") {
			t.Errorf("%s answer file missing virtiofs first-logon command", v)
		}
		if !strings.Contains(text, "enable-ssh.ps1") {
			t.Errorf("%s answer file missing SSH first-logon command", v)
		}
		if strings.Contains(text, "& $s.FullName") {
			t.Errorf("%s answer file did not XML-escape ampersand", v)
		}
	}
}
