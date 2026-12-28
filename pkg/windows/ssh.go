package windows

import (
	"fmt"
	"strings"
)

const (
	// SSHInstallScriptName is placed on the Windows answer ISO to enable
	// passwordless admin SSH access for automated QA provisioning.
	SSHInstallScriptName = "enable-ssh.ps1"
	// SSHReadyMarker is written once sshd is configured and listening.
	SSHReadyMarker = `C:\kdeploy-ssh-ready.txt`
)

// sshFirstLogonCommand locates enable-ssh.ps1 on the answer ISO's CD-ROM drive
// and runs it on first logon.
const sshFirstLogonCommand = `powershell -NoProfile -ExecutionPolicy Bypass -Command "$cd = [IO.DriveInfo]::GetDrives() | Where-Object { $_.DriveType -eq 'CDRom' } | ForEach-Object { $_.Name }; $s = Get-ChildItem $cd -Filter enable-ssh.ps1 -ErrorAction SilentlyContinue | Select-Object -First 1; if ($s) { & $s.FullName }"`

// RenderSSHInstallScript returns the first-logon PowerShell script that
// enables OpenSSH Server for the Administrators group and authorizes publicKey
// (host key used by automation to open an admin shell in the QA guest).
func RenderSSHInstallScript(publicKey string) (string, error) {
	key := strings.TrimSpace(publicKey)
	if key == "" {
		return "", fmt.Errorf("SSH public key is empty")
	}
	if strings.ContainsAny(key, "\r\n\"'") {
		return "", fmt.Errorf("SSH public key must be a single line without quotes")
	}
	if !strings.HasPrefix(key, "ssh-ed25519 ") && !strings.HasPrefix(key, "ssh-rsa ") && !strings.HasPrefix(key, "ecdsa-sha2-") {
		return "", fmt.Errorf("unsupported SSH public key type")
	}
	return strings.ReplaceAll(`$ErrorActionPreference = 'Continue'
$key = '__KEY__'
$cap = Get-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0' -ErrorAction SilentlyContinue
if ($cap -and $cap.State -ne 'Installed') {
  Add-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0' | Out-Null
}
Set-Service -Name sshd -StartupType Automatic -ErrorAction SilentlyContinue
Start-Service -Name sshd -ErrorAction SilentlyContinue
$rule = Get-NetFirewallRule -Name 'OpenSSH-Server-In-TCP' -ErrorAction SilentlyContinue
if (-not $rule) {
  New-NetFirewallRule -Name 'OpenSSH-Server-In-TCP' -DisplayName 'OpenSSH Server (sshd)' -Enabled True -Direction Inbound -Protocol TCP -Action Allow -LocalPort 22 | Out-Null
}
$adminKeys = 'C:\ProgramData\ssh\administrators_authorized_keys'
$userKeys = Join-Path $env:USERPROFILE '.ssh\authorized_keys'
foreach ($p in @($adminKeys, $userKeys)) {
  $dir = Split-Path -Path $p -Parent
  New-Item -Path $dir -ItemType Directory -Force | Out-Null
  [IO.File]::WriteAllText($p, $key + [Environment]::NewLine)
}
# Windows OpenSSH rejects authorized_keys with inherited permissions.
icacls.exe $adminKeys /inheritance:r /grant '*S-1-5-32-544:(F)' /grant '*S-1-5-18:(F)' | Out-Null
icacls.exe $userKeys /inheritance:r /grant "$env:USERDOMAIN\$env:USERNAME:(F)" /grant '*S-1-5-18:(F)' | Out-Null
Set-Content -Path 'C:\kdeploy-ssh-ready.txt' -Value (Get-Date -Format o)
`, "__KEY__", key), nil
}
