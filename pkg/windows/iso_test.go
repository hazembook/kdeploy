package windows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateAnswerISO(t *testing.T) {
	if _, _, err := ISOTool(); err != nil {
		t.Skipf("ISO creation tool unavailable: %v", err)
	}
	out := filepath.Join(t.TempDir(), "answer.iso")
	xmlData := []byte(`<?xml version="1.0"?><unattend/>`)
	extra := filepath.Join(t.TempDir(), SpiceGuestToolsName)
	if err := os.WriteFile(extra, []byte("MZ"+strings.Repeat("x", 1<<16)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GenerateAnswerISO(xmlData, out, false, extra); err != nil {
		t.Fatalf("GenerateAnswerISO: %v", err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("generated ISO is empty")
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("answer ISO mode = %o, want 600", mode)
	}
}
