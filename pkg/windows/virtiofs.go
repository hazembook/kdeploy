package windows

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	WinFspInstallerName       = "winfsp-2.2.26323.msi"
	WinFspInstallerURL        = "https://github.com/winfsp/winfsp/releases/download/v2.2/winfsp-2.2.26323.msi"
	WinFspInstallerSHA256     = "36ce01f9eedbbe6842b7fb4bedc79d7d4f71983e8aceb6877b46a07b331c7e19"
	VirtioWinMSIName          = "virtio-win-gt-x64.msi"
	VirtioWinMSIURL           = "https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/archive-virtio/virtio-win-0.1.302-1/virtio-win-gt-x64.msi"
	VirtioWinMSISHA256        = "4f4388468a7ac5286bd1f1924ef02e7281a60a600390a7cfcfd55809efc0889f"
	VirtiofsInstallScriptName = "install-virtiofs.ps1"
)

// VirtiofsInstallScript installs WinFsp and the VirtIO-FS driver/service on
// first logon so the configured host share appears as a local drive letter
// under "Devices and drives" without SMB credentials.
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
  Invoke-Msi $virtio @('ADDLOCAL=FE_viofs_driver') | Out-Null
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
	if cacheDir == "" {
		cache, err := os.UserCacheDir()
		if err != nil || cache == "" {
			cache = os.TempDir()
		}
		cacheDir = filepath.Join(cache, "kdeploy")
	}
	candidates := []struct {
		name   string
		url    string
		sha256 string
	}{
		{WinFspInstallerName, WinFspInstallerURL, WinFspInstallerSHA256},
		{VirtioWinMSIName, VirtioWinMSIURL, VirtioWinMSISHA256},
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	dirs := append([]string{cacheDir}, extraDirs...)
	result := make([]string, 0, len(candidates))
	for _, c := range candidates {
		found := ""
		for _, dir := range dirs {
			if dir == "" {
				continue
			}
			path := filepath.Join(dir, c.name)
			if sha256File(path) == c.sha256 {
				found = path
				break
			}
		}
		if found == "" {
			if err := os.MkdirAll(cacheDir, 0o755); err != nil {
				return nil, fmt.Errorf("create cache dir: %w", err)
			}
			resp, err := client.Get(c.url)
			if err != nil {
				return nil, fmt.Errorf("download %s: %w", c.name, err)
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				return nil, fmt.Errorf("download %s: HTTP %d", c.name, resp.StatusCode)
			}
			tmp, err := os.CreateTemp(cacheDir, ".guest-tools-*.msi")
			if err != nil {
				resp.Body.Close()
				return nil, fmt.Errorf("create temp %s: %w", c.name, err)
			}
			_, copyErr := io.Copy(tmp, resp.Body)
			resp.Body.Close()
			closeErr := tmp.Close()
			if copyErr != nil || closeErr != nil {
				os.Remove(tmp.Name())
				return nil, fmt.Errorf("write %s: %v %v", c.name, copyErr, closeErr)
			}
			if sha256File(tmp.Name()) != c.sha256 {
				os.Remove(tmp.Name())
				return nil, fmt.Errorf("SHA-256 mismatch for %s", c.name)
			}
			found = filepath.Join(cacheDir, c.name)
			if err := os.Chmod(tmp.Name(), 0o644); err != nil {
				os.Remove(tmp.Name())
				return nil, fmt.Errorf("chmod %s: %w", c.name, err)
			}
			if err := os.Rename(tmp.Name(), found); err != nil {
				os.Remove(tmp.Name())
				return nil, fmt.Errorf("cache %s: %w", c.name, err)
			}
		}
		result = append(result, found)
	}
	return result, nil
}

func sha256File(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
