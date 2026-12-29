package windows

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/hazembook/kdeploy/pkg/hypervisor"
)

const answerVolumeLabel = "KDeployAnswer"

// ISOTool returns the command and leading arguments for the available ISO
// creation tool. xorriso is preferred, then genisoimage.
func ISOTool() (string, []string, error) {
	if path, err := exec.LookPath("xorriso"); err == nil {
		return path, []string{"-as", "mkisofs"}, nil
	}
	if path, err := exec.LookPath("genisoimage"); err == nil {
		return path, nil, nil
	}
	if path, err := exec.LookPath("mkisofs"); err == nil {
		return path, nil, nil
	}
	return "", nil, fmt.Errorf("no ISO creation tool found (need xorriso or genisoimage)")
}

// GenerateAnswerISO writes answerXML as Autounattend.xml on a small ISO at
// outputPath, plus any extraFiles (copied by base name into the ISO root, such
// as the SPICE guest tools installer and its first-logon script). The ISO
// contains the local administrator password in plain text, so its mode is
// restricted to 0600.
func GenerateAnswerISO(answerXML []byte, outputPath string, useSudo bool, extraFiles ...string) error {
	tool, leading, err := ISOTool()
	if err != nil {
		return err
	}
	if strings.TrimSpace(outputPath) == "" {
		return fmt.Errorf("answer ISO output path is empty")
	}
	workDir, err := os.MkdirTemp("", "kdeploy-windows-*")
	if err != nil {
		return fmt.Errorf("mktemp: %w", err)
	}
	defer os.RemoveAll(workDir)
	if err := os.Chmod(workDir, 0o700); err != nil {
		return fmt.Errorf("chmod work dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "Autounattend.xml"), answerXML, 0o600); err != nil {
		return fmt.Errorf("write Autounattend.xml: %w", err)
	}
	for _, extra := range extraFiles {
		if extra == "" {
			continue
		}
		data, err := os.ReadFile(extra)
		if err != nil {
			return fmt.Errorf("read answer ISO payload %s: %w", extra, err)
		}
		if err := os.WriteFile(filepath.Join(workDir, filepath.Base(extra)), data, 0o644); err != nil {
			return fmt.Errorf("write answer ISO payload %s: %w", filepath.Base(extra), err)
		}
	}
	if err := os.Remove(outputPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old answer ISO: %w", err)
	}

	args := append([]string{}, leading...)
	args = append(args,
		"-quiet",
		"-J",
		"-R",
		"-V", answerVolumeLabel,
		"-o", outputPath,
		workDir,
	)
	var cmd *exec.Cmd
	if useSudo {
		cmd = exec.Command(hypervisor.PrivBin(), append([]string{tool}, args...)...)
	} else {
		cmd = exec.Command(tool, args...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(outputPath)
		return fmt.Errorf("create answer ISO: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	if useSudo {
		if out, err := exec.Command(hypervisor.PrivBin(), "chmod", "600", outputPath).CombinedOutput(); err != nil {
			return fmt.Errorf("chmod answer ISO: %w\n%s", err, strings.TrimSpace(string(out)))
		}
	} else if err := os.Chmod(outputPath, 0o600); err != nil {
		return fmt.Errorf("chmod answer ISO: %w", err)
	}
	return nil
}
