package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/detect"
	"github.com/hazembook/kdeploy/pkg/lab"
)

func plainUI(out *bytes.Buffer) *ui.UI {
	interactive := false
	return ui.NewWithOptions(ui.Options{
		Out:         out,
		Err:         out,
		Env:         []string{"TERM=dumb"},
		Interactive: &interactive,
		Width:       100,
	})
}

func TestRenderLabProfile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	profiles, err := lab.LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	renderLabProfile(plainUI(&out), profiles["rhcsa-ch01"])
	got := out.String()
	for _, want := range []string{"rhcsa-ch01", "server1", "server2", "192.168.0.110/24", "rhcsa-lab"} {
		if !strings.Contains(got, want) {
			t.Errorf("profile output missing %q:\n%s", want, got)
		}
	}
}

func TestLabDiskSpaceKB(t *testing.T) {
	resolved := lab.Resolved{Nodes: []lab.ResolvedNode{
		{PrimarySize: "20G", DataDiskSizes: []string{"250M", "5G"}},
		{PrimarySize: "20G"},
	}}
	want := uint64(45*1024*1024 + 250*1024)
	if got := labDiskSpaceKB(resolved); got != want {
		t.Errorf("labDiskSpaceKB = %d, want %d", got, want)
	}
	if got := labDiskSpaceKB(lab.Resolved{}); got != diskSpaceMinKB {
		t.Errorf("empty lab = %d, want %d", got, diskSpaceMinKB)
	}
}

func TestRenderLabReview(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	profiles, err := lab.LoadAll()
	if err != nil {
		t.Fatal(err)
	}
	images := []detect.ScannedImage{{
		Path:     "/images/Rocky-9.qcow2",
		Filename: "Rocky-9.qcow2",
		OS:       detect.DetectOS("Rocky-9.qcow2"),
	}}
	resolved, err := lab.Resolve(profiles["rhcsa-ch01"], images, "/storage")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	renderLabReview(plainUI(&out), resolved)
	got := out.String()
	for _, want := range []string{"Lab review", "Node server1", "Node server2", "250M", "rhcsa-lab"} {
		if !strings.Contains(got, want) {
			t.Errorf("review output missing %q:\n%s", want, got)
		}
	}
}
