package cmd

import (
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

func TestCompleteLabProfiles(t *testing.T) {
	names, directive := completeLabProfiles(nil, nil, "")
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Fatalf("directive = %v, want NoFileComp", directive)
	}
	for _, want := range []string{"rhcsa-ch01", "prolug-k8s"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing profile %q in %v", want, names)
		}
	}
}

func TestCompleteLabProfilesPrefix(t *testing.T) {
	names, _ := completeLabProfiles(nil, nil, "rhcsa")
	if !reflect.DeepEqual(names, []string{"rhcsa-ch01"}) {
		t.Fatalf("names = %v, want [rhcsa-ch01]", names)
	}
}

func TestCompleteImageKeys(t *testing.T) {
	names, _ := completeImageKeys(nil, nil, "rocky")
	want := []string{"rocky10", "rocky8", "rocky9"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	names, _ = completeImageKeys(nil, nil, "windows")
	want = []string{"windows10", "windows11", "windows11-eval"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("windows names = %v, want %v", names, want)
	}
}

func TestCompleteStopsAfterOneArg(t *testing.T) {
	functions := map[string]cobra.CompletionFunc{
		"vm":       completeVMNames,
		"profiles": completeLabProfiles,
		"applied":  completeAppliedLabs,
		"images":   completeImageKeys,
	}
	for name, fn := range functions {
		names, directive := fn(nil, []string{"one"}, "")
		if len(names) != 0 {
			t.Errorf("%s: names = %v, want none", name, names)
		}
		if directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%s: directive = %v, want NoFileComp", name, directive)
		}
	}
}
