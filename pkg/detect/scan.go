package detect

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ScannedImage struct {
	Path     string
	Filename string
	OS       ImageInfo
}

func Scan(path string) ([]ScannedImage, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var images []ScannedImage
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".qcow2" && ext != ".img" && ext != ".iso" {
			continue
		}
		info := DetectOS(e.Name())
		if ext == ".iso" {
			if !info.IsWindows() {
				continue
			}
		} else if info.IsWindows() {
			// A Windows qcow2/img is a prepared golden image, not a
			// cloud-init image.
			info.Provisioner = ProvisionerWindowsImage
		}
		images = append(images, ScannedImage{
			Path:     filepath.Join(path, e.Name()),
			Filename: e.Name(),
			OS:       info,
		})
	}

	sort.Slice(images, func(i, j int) bool {
		return images[i].Filename < images[j].Filename
	})
	return images, nil
}
