// Package deployprofile defines reusable named presets for `kdeploy deploy`.
// Profiles are embedded in kdeploy and can be added or overridden with YAML
// files in ~/.config/kdeploy/profiles/<name>.yaml.
package deployprofile

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed profiles/*.yaml
var embedded embed.FS

// Profile is a declarative deploy preset. Empty fields fall back to config
// defaults; the flag > profile > config > built-in precedence applies.
type Profile struct {
	Version     int    `yaml:"version"`
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Size        string `yaml:"size"`
	RAM         string `yaml:"ram"`
	CPUs        string `yaml:"cpus"`
	ImageHint   string `yaml:"image"`
	WindowsUser string `yaml:"windows_user"`
	ShareDir    string `yaml:"share_dir"`
	Spice       bool   `yaml:"spice"`
	Virtiofs    bool   `yaml:"virtiofs"`
	AdminSSH    bool   `yaml:"admin_ssh"`
}

var (
	sizePattern = regexp.MustCompile(`^[0-9]+[GM](B)?$`)
	numPattern  = regexp.MustCompile(`^[0-9]+$`)
)

// Parse decodes and validates a single profile YAML document.
func Parse(data []byte) (Profile, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var p Profile
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("parse profile: %w", err)
	}
	if p.Version != 1 {
		return Profile{}, fmt.Errorf("unsupported profile version %d (expected 1)", p.Version)
	}
	if strings.TrimSpace(p.Name) == "" {
		return Profile{}, fmt.Errorf("profile name is required")
	}
	if p.Size != "" && !sizePattern.MatchString(p.Size) {
		return Profile{}, fmt.Errorf("invalid size %q", p.Size)
	}
	if p.RAM != "" && !numPattern.MatchString(p.RAM) {
		return Profile{}, fmt.Errorf("invalid RAM %q", p.RAM)
	}
	if p.CPUs != "" && !numPattern.MatchString(p.CPUs) {
		return Profile{}, fmt.Errorf("invalid CPUs %q", p.CPUs)
	}
	return p, nil
}

// UserDir returns the directory for user-defined profile YAML files.
func UserDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "kdeploy", "profiles")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".config", "kdeploy", "profiles")
	}
	return filepath.Join(home, ".config", "kdeploy", "profiles")
}

// LoadAll returns embedded profiles overlaid with user profiles of the same name.
func LoadAll() (map[string]Profile, error) {
	out := map[string]Profile{}
	entries, err := embedded.ReadDir("profiles")
	if err != nil {
		return nil, fmt.Errorf("read embedded profiles: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		data, err := embedded.ReadFile("profiles/" + entry.Name())
		if err != nil {
			return nil, err
		}
		p, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("embedded %s: %w", entry.Name(), err)
		}
		out[p.Name] = p
	}

	userFiles, err := filepath.Glob(filepath.Join(UserDir(), "*.yaml"))
	if err != nil {
		return nil, fmt.Errorf("list user profiles: %w", err)
	}
	for _, path := range userFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		p, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("user profile %s: %w", path, err)
		}
		out[p.Name] = p
	}
	return out, nil
}

// Names returns sorted profile names.
func Names(profiles map[string]Profile) []string {
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
