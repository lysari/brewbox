package runtime

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDefaultRegistry(t *testing.T) {
	reg := DefaultRegistry()

	for _, name := range []string{"php", "node", "python"} {
		if reg.Detector(name) == nil {
			t.Errorf("DefaultRegistry().Detector(%q) = nil", name)
		}
	}
	if reg.Detector("ruby") != nil {
		t.Errorf("DefaultRegistry().Detector(\"ruby\") != nil")
	}
}

func TestRegistryDetectPreflight(t *testing.T) {
	reg := DefaultRegistry()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".php-version"), "8.3\n")
	writeTestFile(t, filepath.Join(dir, ".nvmrc"), "22\n")
	writeTestFile(t, filepath.Join(dir, ".python-version"), "3.12\n")

	tests := []struct {
		cmd            string
		wantRuntime    string
		wantConstraint string
	}{
		{cmd: "laravel", wantRuntime: "php", wantConstraint: "8.3"},
		{cmd: "npx", wantRuntime: "node", wantConstraint: "22"},
		{cmd: "poetry", wantRuntime: "python", wantConstraint: "3.12"},
	}

	for _, tc := range tests {
		req, err := reg.DetectPreflight(dir, tc.cmd, "")
		if err != nil {
			t.Fatalf("DetectPreflight(%q) error: %v", tc.cmd, err)
		}
		if req == nil || req.Runtime != tc.wantRuntime || req.Constraint != tc.wantConstraint {
			t.Errorf("DetectPreflight(%q) = %+v, want %s %s", tc.cmd, req, tc.wantRuntime, tc.wantConstraint)
		}
	}

	req, err := reg.DetectPreflight(dir, "git", "")
	if err != nil {
		t.Fatalf("DetectPreflight(git) unexpected error: %v", err)
	}
	if req != nil {
		t.Errorf("DetectPreflight(git) = %+v, want nil", req)
	}
}

func TestRegistryDetectFromOutputAndResolve(t *testing.T) {
	reg := DefaultRegistry()

	req, ok := reg.DetectFromOutput("laravel/framework v12.0.0 requires php ^8.3 -> your php version (8.2.20) does not satisfy that requirement.")
	if !ok || req == nil {
		t.Fatal("DetectFromOutput() expected match for Composer error")
	}
	formula, err := reg.ResolveFormula(*req, []string{"php@8.2", "php@8.3"})
	if err != nil {
		t.Fatalf("ResolveFormula() error: %v", err)
	}
	if formula != "php@8.3" {
		t.Errorf("ResolveFormula() = %q, want php@8.3", formula)
	}

	if _, err := reg.ResolveFormula(Requirement{Runtime: "ruby", Constraint: "3.3"}, nil); !errors.Is(err, ErrUnknownRuntime) {
		t.Errorf("ResolveFormula(ruby) err = %v, want ErrUnknownRuntime", err)
	}

	if _, ok := reg.DetectFromOutput("   "); ok {
		t.Error("DetectFromOutput(whitespace) = true, want false")
	}
}
