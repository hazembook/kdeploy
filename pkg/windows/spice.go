package windows

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	// SpiceGuestToolsName is the official Windows SPICE guest tools installer.
	// It provides vdagent (clipboard and QXL display) and spice-webdavd
	// (native SPICE shared folder).
	SpiceGuestToolsName = "spice-guest-tools-latest.exe"
	// SpiceGuestToolsURL is the upstream installer URL.
	SpiceGuestToolsURL = "https://www.spice-space.org/download/windows/spice-guest-tools/spice-guest-tools-latest.exe"
	// SpiceInstallScriptName is placed on the unattended answer ISO alongside
	// the SPICE installer and invoked on first logon.
	SpiceInstallScriptName = "install-spice-tools.ps1"
)

// SpiceInstallScript runs silently on first logon to install clipboard and
// WebDAV folder-sharing support with no manual guest steps. It prefers the
// official winget MSI packages (hash-verified, truly silent) when online and
// falls back to the embedded spice-guest-tools installer offline.
const SpiceInstallScript = `$ErrorActionPreference = 'Continue'
$log = Join-Path $env:TEMP 'kdeploy-spice-install.log'
function Install-WingetPackage([string]$Id) {
  if (-not (Get-Command -Name 'winget.exe' -ErrorAction SilentlyContinue)) { return $false }
  $wingetArgs = @('install', '-e', '--id', $Id, '--silent',
            '--accept-package-agreements', '--accept-source-agreements', '--disable-interactivity')
  $p = Start-Process -FilePath 'winget.exe' -ArgumentList $wingetArgs -Wait -PassThru -NoNewWindow
  if ($p.ExitCode -ne 0) {
    Add-Content -Path $log -Value "winget $Id exit code: $($p.ExitCode)"
    return $false
  }
  return $true
}

$vdagent = Get-Service -Name 'vdagent' -ErrorAction SilentlyContinue
$webdav = Get-Service -Name 'spice-webdavd' -ErrorAction SilentlyContinue
if (-not $vdagent -and (Install-WingetPackage 'Spice.VDAgent')) {
  $vdagent = Get-Service -Name 'vdagent' -ErrorAction SilentlyContinue
}
if (-not $vdagent) {
  $src = Join-Path $PSScriptRoot 'spice-guest-tools-latest.exe'
  if (Test-Path -LiteralPath $src) {
    $dest = Join-Path $env:TEMP 'spice-guest-tools-latest.exe'
    Copy-Item -LiteralPath $src -Destination $dest -Force
    try { Unblock-File -LiteralPath $dest -ErrorAction Stop } catch { }
    $p = Start-Process -FilePath $dest -ArgumentList '/S' -Wait -PassThru
    if ($p.ExitCode -ne 0) {
      Add-Content -Path $log -Value "spice-guest-tools exit code: $($p.ExitCode)"
    }
  }
}
if (-not $webdav) {
  Install-WingetPackage 'Spice.SpiceWebDAVd' | Out-Null
}
Start-Service -Name vdagent -ErrorAction SilentlyContinue
Start-Service -Name spice-webdavd -ErrorAction SilentlyContinue
`

// SpiceToolsOptions configures where to find or download the guest tools.
type SpiceToolsOptions struct {
	CacheDir  string
	ExtraDirs []string
	Client    *http.Client
	URL       string
}

// EnsureSpiceGuestTools returns a local path to a valid Windows SPICE guest
// tools installer. It checks the cache and ExtraDirs first, then downloads the
// official installer into CacheDir if none is available.
func EnsureSpiceGuestTools(opts SpiceToolsOptions) (string, error) {
	if opts.CacheDir == "" {
		cache, err := os.UserCacheDir()
		if err != nil || cache == "" {
			cache = os.TempDir()
		}
		opts.CacheDir = filepath.Join(cache, "kdeploy")
	}
	candidates := append([]string{opts.CacheDir}, opts.ExtraDirs...)
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, SpiceGuestToolsName)
		if validSpiceInstaller(path) {
			return path, nil
		}
	}

	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return "", fmt.Errorf("create cache dir: %w", err)
	}
	url := opts.URL
	if url == "" {
		url = SpiceGuestToolsURL
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("download SPICE guest tools: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download SPICE guest tools: HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(opts.CacheDir, ".spice-guest-tools-*.exe")
	if err != nil {
		return "", fmt.Errorf("create temp installer: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write SPICE installer: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close SPICE installer: %w", err)
	}
	if !validSpiceInstaller(tmp.Name()) {
		return "", fmt.Errorf("downloaded SPICE guest tools failed validation")
	}
	dest := filepath.Join(opts.CacheDir, SpiceGuestToolsName)
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", fmt.Errorf("chmod SPICE installer: %w", err)
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return "", fmt.Errorf("install SPICE installer in cache: %w", err)
	}
	return dest, nil
}

func validSpiceInstaller(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() < 1<<16 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 2)
	if _, err := f.Read(magic); err != nil {
		return false
	}
	return string(magic) == "MZ"
}
