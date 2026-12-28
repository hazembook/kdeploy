package detect

import "strings"

// Provisioner identifies how kdeploy prepares a guest from an image.
type Provisioner string

const (
	// ProvisionerCloudInit creates an overlay and a cloud-init seed ISO.
	ProvisionerCloudInit Provisioner = "cloud-init"
	// ProvisionerWindowsUnattend installs Windows from an ISO with an
	// Autounattend.xml answer file.
	ProvisionerWindowsUnattend Provisioner = "windows-unattend"
	// ProvisionerWindowsImage boots a prepared Windows golden qcow2 image.
	ProvisionerWindowsImage Provisioner = "windows-image"
)

type ImageInfo struct {
	OSVariant   string
	Distro      string
	Release     string
	Provisioner Provisioner
}

// IsWindows reports whether this image is a Windows guest image.
func (i ImageInfo) IsWindows() bool {
	return i.Distro == "windows" || i.Provisioner == ProvisionerWindowsUnattend || i.Provisioner == ProvisionerWindowsImage
}

func DetectOS(filename string) ImageInfo {
	lower := strings.ToLower(filename)
	compact := strings.NewReplacer("_", "", "-", "", " ", "", ".", "").Replace(lower)

	switch {
	case strings.Contains(compact, "win11") || strings.Contains(compact, "windows11"):
		return windowsInfo("win11", "11")
	case strings.Contains(compact, "cliententerpriseeval") &&
		(strings.Contains(compact, "26300") || strings.Contains(compact, "26200") ||
			strings.Contains(compact, "26100") || strings.Contains(compact, "26h2") ||
			strings.Contains(compact, "26h1")):
		// kdeploy download windows11-eval saves Microsoft's original
		// <build>.<version>_..._CLIENTENTERPRISEEVAL_... ISO filename.
		return windowsInfo("win11", "11")
	case strings.Contains(compact, "win10") || strings.Contains(compact, "windows10"):
		return windowsInfo("win10", "10")
	case strings.Contains(compact, "win7") || strings.Contains(compact, "windows7"):
		return windowsInfo("win7", "7")
	case contains(lower, "rocky", "10"):
		return linuxInfo("rocky10", "rocky", "10")
	case contains(lower, "rocky", "9"):
		return linuxInfo("rocky9", "rocky", "9")
	case contains(lower, "rocky", "8"):
		return linuxInfo("rocky8", "rocky", "8")
	case contains(lower, "alma", "10"):
		return linuxInfo("almalinux10", "almalinux", "10")
	case contains(lower, "alma", "9"):
		return linuxInfo("almalinux9", "almalinux", "9")
	case contains(lower, "alma", "8"):
		return linuxInfo("almalinux8", "almalinux", "8")
	case contains(lower, "noble") || contains(lower, "24.04") || strings.HasSuffix(lower, "2404"):
		return linuxInfo("ubuntu24.04", "ubuntu", "24.04")
	case contains(lower, "jammy") || contains(lower, "22.04") || strings.HasSuffix(lower, "2204"):
		return linuxInfo("ubuntu22.04", "ubuntu", "22.04")
	case contains(lower, "focal") || contains(lower, "20.04") || strings.HasSuffix(lower, "2004"):
		return linuxInfo("ubuntu20.04", "ubuntu", "20.04")
	case contains(lower, "debian", "13"):
		return linuxInfo("debian13", "debian", "13")
	case contains(lower, "debian", "12"):
		return linuxInfo("debian12", "debian", "12")
	case contains(lower, "debian", "11"):
		return linuxInfo("debian11", "debian", "11")
	case contains(lower, "alpine", "3.23"):
		return linuxInfo("alpinelinux3.23", "alpine", "3.23")
	case contains(lower, "alpine", "3.22"):
		return linuxInfo("alpinelinux3.22", "alpine", "3.22")
	case contains(lower, "fedora", "41"):
		return linuxInfo("fedora41", "fedora", "41")
	case contains(lower, "fedora", "40"):
		return linuxInfo("fedora40", "fedora", "40")
	default:
		return linuxInfo("generic", "unknown", "unknown")
	}
}

func linuxInfo(variant, distro, release string) ImageInfo {
	return ImageInfo{
		OSVariant:   variant,
		Distro:      distro,
		Release:     release,
		Provisioner: ProvisionerCloudInit,
	}
}

func windowsInfo(variant, release string) ImageInfo {
	return ImageInfo{
		OSVariant:   variant,
		Distro:      "windows",
		Release:     release,
		Provisioner: ProvisionerWindowsUnattend,
	}
}

func contains(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
