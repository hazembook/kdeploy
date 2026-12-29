package windows

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
)

// Version is a supported Windows unattended-install profile.
type Version string

const (
	Version10 Version = "win10"
	Version11 Version = "win11"
	Version7  Version = "win7"
)

// ParseVersion validates a Windows OS variant from pkg/detect.
func ParseVersion(value string) (Version, error) {
	v := Version(strings.ToLower(strings.TrimSpace(value)))
	switch v {
	case Version10, Version11, Version7:
		return v, nil
	default:
		return "", fmt.Errorf("unsupported Windows version %q: use win10, win11, or win7", value)
	}
}

// Label returns a human-readable version name.
func (v Version) Label() string {
	switch v {
	case Version10:
		return "Windows 10"
	case Version11:
		return "Windows 11"
	case Version7:
		return "Windows 7"
	default:
		return string(v)
	}
}

func (v Version) IsUEFI() bool             { return v == Version10 || v == Version11 }
func (v Version) RequiresSecureBoot() bool { return v == Version11 }
func (v Version) RequiresTPM() bool        { return v == Version11 }

// MinDiskGB is the minimum primary disk size we allow for the profile.
func (v Version) MinDiskGB() int {
	if v == Version7 {
		return 20
	}
	return 64
}

// MinRAMMB is the minimum memory we allow for the profile.
func (v Version) MinRAMMB() int {
	if v == Version7 {
		return 2048
	}
	return 4096
}

// Config is the input used to render Autounattend.xml.
type Config struct {
	Version      Version
	ComputerName string
	Username     string
	Password     string
	ProductKey   string
	Locale       string
	ImageIndex   int
}

var (
	computerNamePattern = regexp.MustCompile(`^[A-Z0-9-]+$`)
	usernamePattern     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,19}$`)
	localePattern       = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	productKeyPattern   = regexp.MustCompile(`^[A-Z0-9]{5}(-[A-Z0-9]{5}){4}$`)
)

// NewConfig normalizes profile defaults and validates the result.
func NewConfig(version Version, vmName, username, password, productKey string) (Config, error) {
	cfg := Config{
		Version:      version,
		ComputerName: SanitizeComputerName(vmName),
		Username:     SanitizeUsername(username),
		Password:     password,
		ProductKey:   normalizeProductKey(productKey),
		Locale:       "en-US",
		ImageIndex:   1,
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Normalize fills defaults and sanitizes names without validating passwords.
func (c Config) Normalize() Config {
	c.Version = Version(strings.ToLower(strings.TrimSpace(string(c.Version))))
	c.ComputerName = SanitizeComputerName(c.ComputerName)
	c.Username = SanitizeUsername(c.Username)
	c.ProductKey = normalizeProductKey(c.ProductKey)
	c.Locale = strings.TrimSpace(c.Locale)
	if c.Locale == "" {
		c.Locale = "en-US"
	}
	if c.ImageIndex == 0 {
		c.ImageIndex = 1
	}
	return c
}

// Validate rejects values that cannot form a safe unattended answer file.
func (c Config) Validate() error {
	switch c.Version {
	case Version10, Version11, Version7:
	default:
		return fmt.Errorf("unsupported Windows version %q", c.Version)
	}
	if !computerNamePattern.MatchString(c.ComputerName) || len(c.ComputerName) > 15 {
		return fmt.Errorf("invalid Windows computer name %q", c.ComputerName)
	}
	if !usernamePattern.MatchString(c.Username) {
		return fmt.Errorf("invalid Windows username %q: use 1-20 letters/digits/._- starting with a letter", c.Username)
	}
	if strings.TrimSpace(c.Password) == "" {
		return fmt.Errorf("Windows local administrator password must not be empty")
	}
	if c.ProductKey != "" && !productKeyPattern.MatchString(c.ProductKey) {
		return fmt.Errorf("invalid Windows product key: expected XXXXX-XXXXX-XXXXX-XXXXX-XXXXX")
	}
	if !localePattern.MatchString(c.Locale) {
		return fmt.Errorf("invalid Windows locale %q", c.Locale)
	}
	if c.ImageIndex < 1 {
		return fmt.Errorf("Windows image index must be at least 1")
	}
	return nil
}

// SanitizeComputerName turns a VM name into a valid Windows computer name
// (15 characters maximum, letters/digits/hyphens).
func SanitizeComputerName(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > 15 {
		name = strings.TrimRight(name[:15], "-")
	}
	if name == "" {
		return "KDEPLOY-VM"
	}
	allDigits := true
	for _, r := range name {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		name = "KD-" + name
		if len(name) > 15 {
			name = name[:15]
		}
		name = strings.TrimRight(name, "-")
	}
	if name == "" {
		return "KDEPLOY-VM"
	}
	return name
}

// SanitizeUsername turns a login name into a safe local Windows username.
func SanitizeUsername(raw string) string {
	raw = strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	name := strings.TrimRight(b.String(), ".-")
	if len(name) > 20 {
		name = strings.TrimRight(name[:20], ".-")
	}
	if name == "" || !((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) {
		return "kdeploy"
	}
	return name
}

func normalizeProductKey(raw string) string {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	raw = strings.ReplaceAll(raw, " ", "")
	raw = strings.ReplaceAll(raw, "-", "")
	if raw == "" {
		return ""
	}
	if len(raw) != 25 {
		return raw
	}
	var groups []string
	for i := 0; i < len(raw); i += 5 {
		groups = append(groups, raw[i:i+5])
	}
	return strings.Join(groups, "-")
}

// ValidateProductKey checks an optional product key. Empty is valid.
func ValidateProductKey(raw string) error {
	key := normalizeProductKey(raw)
	if key == "" {
		return nil
	}
	if !productKeyPattern.MatchString(key) {
		return fmt.Errorf("invalid Windows product key: expected XXXXX-XXXXX-XXXXX-XXXXX-XXXXX")
	}
	return nil
}

func xmlEscape(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

func esc(value string) string { return xmlEscape(value) }

// RenderUnattend produces an Autounattend.xml for the configured Windows
// version. The output is checked to be well-formed XML before returning.
func RenderUnattend(input Config) ([]byte, error) {
	cfg := input.Normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	var out string
	if cfg.Version == Version7 {
		out = renderLegacy(cfg)
	} else {
		out = renderModern(cfg)
	}
	var parsed struct{}
	if err := xml.Unmarshal([]byte(out), &parsed); err != nil {
		return nil, fmt.Errorf("generated Autounattend.xml is not valid XML: %w", err)
	}
	return []byte(out), nil
}

func installFromXML(cfg Config) string {
	if cfg.ProductKey != "" {
		return ""
	}
	return fmt.Sprintf(`
          <InstallFrom>
            <MetaData wcm:action="add">
              <Key>/IMAGE/INDEX</Key>
              <Value>%d</Value>
            </MetaData>
          </InstallFrom>`, cfg.ImageIndex)
}

func productKeyXML(cfg Config) string {
	if cfg.ProductKey == "" {
		return ""
	}
	return fmt.Sprintf(`
              <ProductKey>
                <Key>%s</Key>
                <WillShowUI>OnError</WillShowUI>
              </ProductKey>`, esc(cfg.ProductKey))
}

// spiceFirstLogonCommand locates the answer ISO's install-spice-tools.ps1 on
// any CD-ROM drive and runs it on first logon, so SPICE clipboard and WebDAV
// folder sharing work automatically with no manual guest steps.
const spiceFirstLogonCommand = `powershell -NoProfile -ExecutionPolicy Bypass -Command "$cd = [IO.DriveInfo]::GetDrives() | Where-Object { $_.DriveType -eq 'CDRom' } | ForEach-Object { $_.Name }; $s = Get-ChildItem $cd -Filter install-spice-tools.ps1 -ErrorAction SilentlyContinue | Select-Object -First 1; if ($s) { & $s.FullName }"`

// virtiofsFirstLogonCommand invokes install-virtiofs.ps1 from the answer ISO
// when the virtual machine exposes a virtiofs filesystem device.
const virtiofsFirstLogonCommand = `powershell -NoProfile -ExecutionPolicy Bypass -Command "$cd = [IO.DriveInfo]::GetDrives() | Where-Object { $_.DriveType -eq 'CDRom' } | ForEach-Object { $_.Name }; $s = Get-ChildItem $cd -Filter install-virtiofs.ps1 -ErrorAction SilentlyContinue | Select-Object -First 1; if ($s) { & $s.FullName }"`

func firstLogonCommandsXML() string {
	return fmt.Sprintf(`
      <FirstLogonCommands>
        <SynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>Install WinFsp, VirtIO-FS and VirtIO Serial drivers</Description>
          <CommandLine>%s</CommandLine>
        </SynchronousCommand>
        <SynchronousCommand wcm:action="add">
          <Order>2</Order>
          <Description>Install SPICE guest tools (clipboard and shared folder)</Description>
          <CommandLine>%s</CommandLine>
        </SynchronousCommand>
        <SynchronousCommand wcm:action="add">
          <Order>3</Order>
          <Description>Enable OpenSSH Server for automated QA administration</Description>
          <CommandLine>%s</CommandLine>
        </SynchronousCommand>
      </FirstLogonCommands>`, esc(virtiofsFirstLogonCommand), esc(spiceFirstLogonCommand), esc(sshFirstLogonCommand))
}

func renderModern(cfg Config) string {
	locale := esc(cfg.Locale)
	user := esc(cfg.Username)
	password := esc(cfg.Password)
	computer := esc(cfg.ComputerName)
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <settings pass="windowsPE">
    <component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <SetupUILanguage>
        <UILanguage>%s</UILanguage>
      </SetupUILanguage>
      <InputLocale>%s</InputLocale>
      <SystemLocale>%s</SystemLocale>
      <UILanguage>%s</UILanguage>
      <UserLocale>%s</UserLocale>
    </component>
    <component name="Microsoft-Windows-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <DiskConfiguration>
        <Disk wcm:action="add">
          <DiskID>0</DiskID>
          <WillWipeDisk>true</WillWipeDisk>
          <CreatePartitions>
            <CreatePartition wcm:action="add">
              <Order>1</Order>
              <Type>EFI</Type>
              <Size>100</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>2</Order>
              <Type>MSR</Type>
              <Size>16</Size>
            </CreatePartition>
            <CreatePartition wcm:action="add">
              <Order>3</Order>
              <Type>Primary</Type>
              <Extend>true</Extend>
            </CreatePartition>
          </CreatePartitions>
          <ModifyPartitions>
            <ModifyPartition wcm:action="add">
              <Order>1</Order>
              <PartitionID>1</PartitionID>
              <Format>FAT32</Format>
              <Label>System</Label>
            </ModifyPartition>
            <ModifyPartition wcm:action="add">
              <Order>2</Order>
              <PartitionID>3</PartitionID>
              <Format>NTFS</Format>
              <Label>Windows</Label>
              <Letter>C</Letter>
            </ModifyPartition>
          </ModifyPartitions>
        </Disk>
        <WillShowUI>OnError</WillShowUI>
      </DiskConfiguration>
      <ImageInstall>
        <OSImage>%s
          <InstallTo>
            <DiskID>0</DiskID>
            <PartitionID>3</PartitionID>
          </InstallTo>
          <InstallToAvailablePartition>false</InstallToAvailablePartition>
          <WillShowUI>OnError</WillShowUI>
        </OSImage>
      </ImageInstall>
      <UserData>
        <AcceptEula>true</AcceptEula>
        <FullName>%s</FullName>
        <Organization>kdeploy</Organization>%s
      </UserData>
    </component>
  </settings>
  <settings pass="specialize">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <ComputerName>%s</ComputerName>
      <TimeZone>UTC</TimeZone>
    </component>
  </settings>
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-International-Core" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <InputLocale>%s</InputLocale>
      <SystemLocale>%s</SystemLocale>
      <UILanguage>%s</UILanguage>
      <UserLocale>%s</UserLocale>
    </component>
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <AutoLogon>
        <Password>
          <Value>%s</Value>
          <PlainText>true</PlainText>
        </Password>
        <Enabled>true</Enabled>
        <LogonCount>1</LogonCount>
        <Username>%s</Username>
      </AutoLogon>
      <OOBE>
        <HideEULAPage>true</HideEULAPage>
        <HideLocalAccountScreen>true</HideLocalAccountScreen>
        <HideOnlineAccountScreens>true</HideOnlineAccountScreens>
        <HideWirelessSetupInOOBE>true</HideWirelessSetupInOOBE>
        <ProtectYourPC>3</ProtectYourPC>
      </OOBE>
      <UserAccounts>
        <LocalAccounts>
          <LocalAccount wcm:action="add">
            <Password>
              <Value>%s</Value>
              <PlainText>true</PlainText>
            </Password>
            <Group>Administrators</Group>
            <Name>%s</Name>
            <DisplayName>%s</DisplayName>
          </LocalAccount>
        </LocalAccounts>
      </UserAccounts>%s
    </component>
  </settings>
</unattend>
`, locale, locale, locale, locale, locale,
		installFromXML(cfg), user, productKeyXML(cfg),
		computer,
		locale, locale, locale, locale,
		password, user,
		password, user, user,
		firstLogonCommandsXML())
}

func renderLegacy(cfg Config) string {
	locale := esc(cfg.Locale)
	user := esc(cfg.Username)
	password := esc(cfg.Password)
	computer := esc(cfg.ComputerName)
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <settings pass="windowsPE">
    <component name="Microsoft-Windows-International-Core-WinPE" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <SetupUILanguage>
        <UILanguage>%s</UILanguage>
      </SetupUILanguage>
      <InputLocale>%s</InputLocale>
      <SystemLocale>%s</SystemLocale>
      <UILanguage>%s</UILanguage>
      <UserLocale>%s</UserLocale>
    </component>
    <component name="Microsoft-Windows-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <DiskConfiguration>
        <Disk wcm:action="add">
          <DiskID>0</DiskID>
          <WillWipeDisk>true</WillWipeDisk>
          <CreatePartitions>
            <CreatePartition wcm:action="add">
              <Order>1</Order>
              <Type>Primary</Type>
              <Extend>true</Extend>
            </CreatePartition>
          </CreatePartitions>
          <ModifyPartitions>
            <ModifyPartition wcm:action="add">
              <Order>1</Order>
              <PartitionID>1</PartitionID>
              <Active>true</Active>
              <Format>NTFS</Format>
              <Label>Windows</Label>
              <Letter>C</Letter>
            </ModifyPartition>
          </ModifyPartitions>
        </Disk>
        <WillShowUI>OnError</WillShowUI>
      </DiskConfiguration>
      <ImageInstall>
        <OSImage>%s
          <InstallTo>
            <DiskID>0</DiskID>
            <PartitionID>1</PartitionID>
          </InstallTo>
          <InstallToAvailablePartition>false</InstallToAvailablePartition>
        </OSImage>
      </ImageInstall>
      <UserData>
        <AcceptEula>true</AcceptEula>
        <FullName>%s</FullName>
        <Organization>kdeploy</Organization>%s
      </UserData>
    </component>
  </settings>
  <settings pass="specialize">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <ComputerName>%s</ComputerName>
      <TimeZone>UTC</TimeZone>
    </component>
  </settings>
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-International-Core" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <InputLocale>%s</InputLocale>
      <SystemLocale>%s</SystemLocale>
      <UILanguage>%s</UILanguage>
      <UserLocale>%s</UserLocale>
    </component>
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <AutoLogon>
        <Password>
          <Value>%s</Value>
          <PlainText>true</PlainText>
        </Password>
        <Enabled>true</Enabled>
        <LogonCount>1</LogonCount>
        <Username>%s</Username>
      </AutoLogon>
      <OOBE>
        <HideEULAPage>true</HideEULAPage>
        <ProtectYourPC>3</ProtectYourPC>
      </OOBE>
      <UserAccounts>
        <LocalAccounts>
          <LocalAccount wcm:action="add">
            <Password>
              <Value>%s</Value>
              <PlainText>true</PlainText>
            </Password>
            <Group>Administrators</Group>
            <Name>%s</Name>
            <DisplayName>%s</DisplayName>
          </LocalAccount>
        </LocalAccounts>
      </UserAccounts>%s
    </component>
  </settings>
</unattend>
`, locale, locale, locale, locale, locale,
		installFromXML(cfg), user, productKeyXML(cfg),
		computer,
		locale, locale, locale, locale,
		password, user,
		password, user, user,
		firstLogonCommandsXML())
}
