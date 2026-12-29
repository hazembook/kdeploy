package windows

import (
	"fmt"
	"net/http"
	"strings"
)

const (
	// OpenSSHMSIName is the official Win32-OpenSSH x64 MSI installed offline
	// on first logon (avoids slow/hanging Add-WindowsCapability FoD downloads).
	OpenSSHMSIName   = "OpenSSH-Win64-v10.4.0.0.msi"
	OpenSSHMSIURL    = "https://github.com/PowerShell/Win32-OpenSSH/releases/download/10.4.0.0p1-Preview/OpenSSH-Win64-v10.4.0.0.msi"
	OpenSSHMSISHA256 = "788d8643464a01eb63640a2fd746f9ed23d106b5a901a35f88dc8cd40e446ac9"
	// SSHInstallScriptName is placed on the Windows answer ISO to enable
	// passwordless admin SSH access for automated QA provisioning.
	SSHInstallScriptName = "enable-ssh.ps1"
	// SSHReadyMarker is written once sshd is configured and listening.
	SSHReadyMarker = `C:\kdeploy-ssh-ready.txt`
)

var openSSHMSIFiles = []pinnedFile{
	{OpenSSHMSIName, OpenSSHMSIURL, OpenSSHMSISHA256},
}

// EnsureOpenSSHMSI locates or downloads the SHA-256-verified Win32-OpenSSH MSI.
func EnsureOpenSSHMSI(cacheDir string, extraDirs []string, client *http.Client) ([]string, error) {
	return ensurePinnedFiles(cacheDir, extraDirs, client, openSSHMSIFiles)
}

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
$log = Join-Path $env:TEMP 'kdeploy-ssh-install.log'
$key = '__KEY__'
$svc = Get-Service -Name sshd -ErrorAction SilentlyContinue
if (-not $svc) {
  $msi = Join-Path $PSScriptRoot '`+OpenSSHMSIName+`'
  if (Test-Path -LiteralPath $msi) {
    $argsList = @('/i', ('"' + $msi + '"'), 'ADDLOCAL=Server', '/quiet', '/norestart')
    $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $argsList -Wait -PassThru
    Add-Content -Path $log -Value "OpenSSH MSI exit code: $($p.ExitCode)"
  } else {
    $cap = Get-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0' -ErrorAction SilentlyContinue
    if ($cap -and $cap.State -ne 'Installed') {
      Add-WindowsCapability -Online -Name 'OpenSSH.Server~~~~0.0.1.0' | Out-Null
    }
  }
}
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
Set-Service -Name sshd -StartupType Automatic -ErrorAction SilentlyContinue
Restart-Service -Name sshd -Force -ErrorAction SilentlyContinue
$svc = Get-Service -Name sshd -ErrorAction SilentlyContinue
if ($svc -and $svc.Status -ne 'Running') {
  Start-Service -Name sshd -ErrorAction SilentlyContinue
  $svc = Get-Service -Name sshd -ErrorAction SilentlyContinue
}
if ($svc) {
  Set-Content -Path 'C:\kdeploy-ssh-ready.txt' -Value ((Get-Date -Format o) + ' ' + $svc.Status)
} else {
  Add-Content -Path $log -Value 'sshd service missing after install'
}
`, "__KEY__", key), nil
}
