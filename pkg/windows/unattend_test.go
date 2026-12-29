package windows

import (
	"strings"
	"testing"
)

func TestSanitizeComputerName(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"demo", "DEMO"},
		{"my vm_01.test", "MYVM01TEST"},
		{"1234", "KD-1234"},
		{"a-very-long-vm-name-that-exceeds-15", "A-VERY-LONG-VM"},
		{"---", "KDEPLOY-VM"},
		{"", "KDEPLOY-VM"},
	}
	for _, tt := range tests {
		got := SanitizeComputerName(tt.in)
		if len(got) > 15 || !computerNamePattern.MatchString(got) {
			t.Errorf("SanitizeComputerName(%q) = %q is not a valid computer name", tt.in, got)
		}
		if got != tt.want {
			t.Errorf("SanitizeComputerName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSanitizeUsername(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"Alice", "Alice"},
		{"user.name-1", "user.name-1"},
		{"bad name!", "badname"},
		{"1startsdigit", "kdeploy"},
		{"", "kdeploy"},
		{"averyveryveryverylongusername", "averyveryveryverylon"},
	}
	for _, tt := range tests {
		if got := SanitizeUsername(tt.in); got != tt.want {
			t.Errorf("SanitizeUsername(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNewConfigValidation(t *testing.T) {
	cfg, err := NewConfig(Version11, "test-vm", "alice", "secret", "")
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if cfg.ComputerName != "TEST-VM" || cfg.Locale != "en-US" || cfg.ImageIndex != 1 {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if _, err := NewConfig(Version11, "vm", "alice", "", ""); err == nil {
		t.Error("empty password accepted")
	}
	if _, err := NewConfig("win95", "vm", "alice", "secret", ""); err == nil {
		t.Error("unsupported version accepted")
	}
	if _, err := NewConfig(Version11, "vm", "alice", "secret", "not-a-key"); err == nil {
		t.Error("bad product key accepted")
	}
	cfg, err = NewConfig(Version10, "vm", "alice", "secret", "abcde-fghij-klmno-pqrst-uvwxy")
	if err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	if cfg.ProductKey != "ABCDE-FGHIJ-KLMNO-PQRST-UVWXY" {
		t.Errorf("ProductKey = %q", cfg.ProductKey)
	}
}

func TestRenderUnattendModernUEFI(t *testing.T) {
	cfg, err := NewConfig(Version11, "test-vm", "alice", "S3cret&<x>", "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderUnattend(cfg)
	if err != nil {
		t.Fatalf("RenderUnattend: %v", err)
	}
	text := string(out)
	for _, want := range []string{
		"<Type>EFI</Type>",
		"<Type>MSR</Type>",
		"<PartitionID>3</PartitionID>",
		"<ComputerName>TEST-VM</ComputerName>",
		"<Name>alice</Name>",
		"<Value>S3cret&amp;&lt;x&gt;</Value>",
		"/IMAGE/INDEX",
		"<Group>Administrators</Group>",
		"<AutoLogon>",
		"<LogonCount>1</LogonCount>",
		"<Username>alice</Username>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("modern answer file missing %q", want)
		}
	}
	if strings.Contains(text, "<Active>true</Active>") {
		t.Error("modern answer file used legacy BIOS partition layout")
	}
}

func TestRenderUnattendWithProductKey(t *testing.T) {
	cfg, err := NewConfig(Version10, "test-vm", "alice", "secret", "abcde-fghij-klmno-pqrst-uvwxy")
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderUnattend(cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "<Key>ABCDE-FGHIJ-KLMNO-PQRST-UVWXY</Key>") {
		t.Error("product key missing from answer file")
	}
	if strings.Contains(text, "/IMAGE/INDEX") {
		t.Error("InstallFrom should be omitted when product key is set")
	}
}

func TestRenderUnattendLegacy(t *testing.T) {
	cfg, err := NewConfig(Version7, "legacy-vm", "alice", "secret", "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderUnattend(cfg)
	if err != nil {
		t.Fatalf("RenderUnattend: %v", err)
	}
	text := string(out)
	for _, want := range []string{
		"<Active>true</Active>",
		"<PartitionID>1</PartitionID>",
		"<Format>NTFS</Format>",
		"/IMAGE/INDEX",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("legacy answer file missing %q", want)
		}
	}
	if strings.Contains(text, "<Type>EFI</Type>") || strings.Contains(text, "<Type>MSR</Type>") {
		t.Error("legacy answer file used UEFI partition layout")
	}
}

func TestVersionRequirements(t *testing.T) {
	if !Version10.IsUEFI() || !Version11.IsUEFI() || Version7.IsUEFI() {
		t.Error("unexpected UEFI matrix")
	}
	if Version10.RequiresSecureBoot() || Version10.RequiresTPM() {
		t.Error("Windows 10 should not require Secure Boot/TPM")
	}
	if !Version11.RequiresSecureBoot() || !Version11.RequiresTPM() {
		t.Error("Windows 11 must require Secure Boot/TPM")
	}
	if Version11.MinDiskGB() != 64 || Version11.MinRAMMB() != 4096 {
		t.Error("unexpected Windows 11 minimums")
	}
}
