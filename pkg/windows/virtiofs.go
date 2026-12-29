package windows

import (
	"net/http"
)

const (
	WinFspInstallerName   = "winfsp-2.2.26323.msi"
	WinFspInstallerURL    = "https://github.com/winfsp/winfsp/releases/download/v2.2/winfsp-2.2.26323.msi"
	WinFspInstallerSHA256 = "36ce01f9eedbbe6842b7fb4bedc79d7d4f71983e8aceb6877b46a07b331c7e19"
	VirtioWinMSIName      = "virtio-win-gt-x64.msi"
	VirtioWinMSIURL       = "https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/archive-virtio/virtio-win-0.1.302-1/virtio-win-gt-x64.msi"
	VirtioWinMSISHA256    = "4f4388468a7ac5286bd1f1924ef02e7281a60a600390a7cfcfd55809efc0889f"
	// VirtiofsInstallScriptName is placed on the answer ISO and invoked on
	// first logon.
	VirtiofsInstallScriptName = "install-virtiofs.ps1"
)

// VirtiofsInstallScript installs WinFsp and the VirtIO-FS driver/service (plus
// the VirtIO Serial driver required by SPICE vdagent) on first logon so the
// configured host share appears as a local drive letter under "Devices and
// drives" without SMB credentials.
const VirtiofsInstallScript = `$ErrorActionPreference = 'Continue'
$log = Join-Path $env:TEMP 'kdeploy-virtiofs-install.log'
function Invoke-Msi([string]$Path, [string[]]$Extra) {
  $argsList = @('/i', ('"' + $Path + '"'), '/quiet', '/passive', '/qn', '/norestart') + $Extra
  $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $argsList -Wait -PassThru
  if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
    Add-Content -Path $log -Value "$Path exit code: $($p.ExitCode)"
    return $false
  }
  return $true
}

if (-not (Get-Service -Name 'WinFsp.Launcher' -ErrorAction SilentlyContinue)) {
  $winfsp = Join-Path $PSScriptRoot 'winfsp-2.2.26323.msi'
  if (Test-Path -LiteralPath $winfsp) {
    Invoke-Msi $winfsp @() | Out-Null
  } elseif (Get-Command -Name 'winget.exe' -ErrorAction SilentlyContinue) {
    $wingetArgs = @('install', '-e', '--id', 'WinFsp.WinFsp', '--silent',
                    '--accept-package-agreements', '--accept-source-agreements', '--disable-interactivity')
    Start-Process -FilePath 'winget.exe' -ArgumentList $wingetArgs -Wait -PassThru -NoNewWindow | Out-Null
  }
}

$virtio = Join-Path $PSScriptRoot 'virtio-win-gt-x64.msi'
if (Test-Path -LiteralPath $virtio) {
  Invoke-Msi $virtio @('ADDLOCAL=FE_viofs_driver,FE_vioserial_driver') | Out-Null
}

if (Get-Service -Name 'VirtioFsSvc' -ErrorAction SilentlyContinue) {
  & sc.exe config 'VirtioFsSvc' 'start=' 'auto' 'depend=' 'WinFsp.Launcher' | Out-Null
  $reg = 'HKLM:\Software\VirtIO-FS'
  New-Item -Path $reg -Force | Out-Null
  New-ItemProperty -Path $reg -Name 'Tag' -Value 'marbello' -PropertyType String -Force | Out-Null
  New-ItemProperty -Path $reg -Name 'MountPoint' -Value 'Z:' -PropertyType String -Force | Out-Null
  # NTFS filesystem name is required for elevated executables on Z:.
  New-ItemProperty -Path $reg -Name 'FileSystemName' -Value 'NTFS' -PropertyType String -Force | Out-Null
  & sc.exe start 'VirtioFsSvc' | Out-Null
}
`

// EnsureVirtiofsGuestTools locates pinned WinFsp and virtio-win guest tools
// MSIs in ExtraDirs or CacheDir, downloading and SHA-256 verifying them if
// necessary. It returns their paths in order: WinFsp, virtio-win.
func EnsureVirtiofsGuestTools(cacheDir string, extraDirs []string, client *http.Client) ([]string, error) {
	return ensurePinnedFiles(cacheDir, extraDirs, client, virtiofsMSIFiles)
}
