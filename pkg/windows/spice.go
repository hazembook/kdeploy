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
	// SpiceGuestToolsName is the legacy bundled NSIS guest tools installer,
	// kept as a manual/offline fallback in the QA payload.
	SpiceGuestToolsName = "spice-guest-tools-latest.exe"
	// SpiceGuestToolsURL is the upstream NSIS installer URL.
	SpiceGuestToolsURL = "https://www.spice-space.org/download/windows/spice-guest-tools/spice-guest-tools-latest.exe"

	// Official MSI packages (WHQL / silent, no driver-install prompts).
	SpiceVDAgentMSIName   = "spice-vdagent-x64-0.10.0.msi"
	SpiceVDAgentMSIURL    = "https://www.spice-space.org/download/windows/vdagent/vdagent-win-0.10.0/spice-vdagent-x64-0.10.0.msi"
	SpiceVDAgentMSISHA256 = "77629435705bc27dd7d2525e9d2084f72dbab5fdbf310e812f91332fe18d00eb"
	SpiceWebDAVdMSIName   = "spice-webdavd-x64-2.4.msi"
	SpiceWebDAVdMSIURL    = "https://www.spice-space.org/download/windows/spice-webdavd/spice-webdavd-x64-2.4.msi"
	SpiceWebDAVdMSISHA256 = "f278c17fca6b129eb5c9a46b8634af2ecfaf3bca8903eb9a5c7874f0e45f82b9"
	// SpiceInstallScriptName is placed on the unattended answer ISO alongside
	// the SPICE MSIs and invoked on first logon.
	SpiceInstallScriptName = "install-spice-tools.ps1"
)

// SpiceInstallScript runs silently on first logon to install clipboard and
// WebDAV folder-sharing support with no manual guest steps. It installs the
// official MSI packages (bundled on the answer ISO, or winget when online) and
// never runs the prompt-prone legacy NSIS virtio bundle.
const SpiceInstallScript = `$ErrorActionPreference = 'Continue'
$log = Join-Path $env:TEMP 'kdeploy-spice-install.log'
function Invoke-Msi([string]$Path) {
  $argsList = @('/i', ('"' + $Path + '"'), '/quiet', '/norestart')
  $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $argsList -Wait -PassThru
  if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
    Add-Content -Path $log -Value "$Path exit code: $($p.ExitCode)"
    return $false
  }
  return $true
}
function Install-WingetPackage([string]$Id) {
  if (-not (Get-Command -Name 'winget.exe' -ErrorAction SilentlyContinue)) { return $false }
  $wingetArgs = @('install', '-e', '--id', $Id, '--silent',
            '--accept-package-agreements', '--accept-source-agreements', '--disable-interactivity')
  $p = Start-Process -FilePath 'winget.exe' -ArgumentList $wingetArgs -Wait -PassThru -NoNewWindow
  return ($p.ExitCode -eq 0)
}

$vdagent = Get-Service -Name 'spice-agent','vdagent' -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $vdagent) {
  $msi = Join-Path $PSScriptRoot 'spice-vdagent-x64-0.10.0.msi'
  if (Test-Path -LiteralPath $msi) {
    Invoke-Msi $msi | Out-Null
  } else {
    Install-WingetPackage 'Spice.VDAgent' | Out-Null
  }
}
$webdav = Get-Service -Name 'spice-webdavd' -ErrorAction SilentlyContinue
if (-not $webdav) {
  $msi = Join-Path $PSScriptRoot 'spice-webdavd-x64-2.4.msi'
  if (Test-Path -LiteralPath $msi) {
    Invoke-Msi $msi | Out-Null
  } else {
    Install-WingetPackage 'Spice.SpiceWebDAVd' | Out-Null
  }
}
Start-Service -Name spice-agent,vdagent -ErrorAction SilentlyContinue
Start-Service -Name spice-webdavd -ErrorAction SilentlyContinue
`

// SpiceToolsOptions configures where to find or download the guest tools.
type SpiceToolsOptions struct {
	CacheDir  string
	ExtraDirs []string
	Client    *http.Client
	URL       string
}

type pinnedFile struct {
	name   string
	url    string
	sha256 string
}

var (
	spiceMSIFiles = []pinnedFile{
		{SpiceVDAgentMSIName, SpiceVDAgentMSIURL, SpiceVDAgentMSISHA256},
		{SpiceWebDAVdMSIName, SpiceWebDAVdMSIURL, SpiceWebDAVdMSISHA256},
	}
	virtiofsMSIFiles = []pinnedFile{
		{WinFspInstallerName, WinFspInstallerURL, WinFspInstallerSHA256},
		{VirtioWinMSIName, VirtioWinMSIURL, VirtioWinMSISHA256},
	}
)

// EnsureSpiceMSIs locates (or downloads and SHA-256 verifies) the pinned
// spice-vdagent and spice-webdavd MSI packages.
func EnsureSpiceMSIs(cacheDir string, extraDirs []string, client *http.Client) ([]string, error) {
	return ensurePinnedFiles(cacheDir, extraDirs, client, spiceMSIFiles)
}

// EnsureSpiceGuestTools returns a local path to a valid Windows SPICE guest
// tools installer (legacy NSIS fallback).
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

func ensurePinnedFiles(cacheDir string, extraDirs []string, client *http.Client, files []pinnedFile) ([]string, error) {
	if cacheDir == "" {
		cache, err := os.UserCacheDir()
		if err != nil || cache == "" {
			cache = os.TempDir()
		}
		cacheDir = filepath.Join(cache, "kdeploy")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	dirs := append([]string{cacheDir}, extraDirs...)
	result := make([]string, 0, len(files))
	for _, c := range files {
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
