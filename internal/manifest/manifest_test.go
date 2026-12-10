package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assertValidateError(t *testing.T, m *Manifest, wantSub string) {
	t.Helper()
	err := m.Validate()
	if err == nil {
		t.Fatalf("Validate() = nil, want error containing %q", wantSub)
	}
	if !strings.Contains(err.Error(), wantSub) {
		t.Errorf("Validate() error = %q, want substring %q", err.Error(), wantSub)
	}
}

func TestDefault(t *testing.T) {
	m := Default("my-project")
	if m.Version != CurrentVersion {
		t.Fatalf("Version = %d, want %d", m.Version, CurrentVersion)
	}
	if m.Name != "my-project" {
		t.Fatalf("Name = %q, want %q", m.Name, "my-project")
	}
	if m.Packages == nil {
		t.Fatal("Packages is nil, want empty map")
	}
	if len(m.Packages) != 0 {
		t.Fatalf("len(Packages) = %d, want 0", len(m.Packages))
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("Default().Validate() returned error: %v", err)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	want := Default("demo")
	want.Packages["jq"] = Package{Source: SourceIsolated}
	want.Packages["node"] = Package{Source: SourceIsolated, Version: "22"}
	want.Packages["git"] = Package{Source: SourceHost}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if got.Version != want.Version || got.Name != want.Name {
		t.Fatalf("loaded header = {Version:%d Name:%q}, want {Version:%d Name:%q}", got.Version, got.Name, want.Version, want.Name)
	}
	if len(got.Packages) != 3 {
		t.Fatalf("len(Packages) = %d, want 3", len(got.Packages))
	}
	if got.Packages["jq"] != want.Packages["jq"] {
		t.Errorf("jq = %+v, want %+v", got.Packages["jq"], want.Packages["jq"])
	}
	if got.Packages["node"] != want.Packages["node"] {
		t.Errorf("node = %+v, want %+v", got.Packages["node"], want.Packages["node"])
	}
	if got.Packages["git"] != want.Packages["git"] {
		t.Errorf("git = %+v, want %+v", got.Packages["git"], want.Packages["git"])
	}
}

func TestLoadRootManifest(t *testing.T) {
	rootPath := filepath.Join("..", "..", FileName)
	m, err := Load(rootPath)
	if err != nil {
		t.Fatalf("Load(%q) failed: %v", rootPath, err)
	}
	if m.Version != 1 {
		t.Errorf("Version = %d, want 1", m.Version)
	}
	if m.Packages["jq"] != (Package{Source: SourceIsolated}) {
		t.Errorf("jq = %+v, want isolated", m.Packages["jq"])
	}
	if m.Packages["node"] != (Package{Source: SourceIsolated, Version: "22"}) {
		t.Errorf("node = %+v, want isolated v22", m.Packages["node"])
	}
	if m.Packages["git"] != (Package{Source: SourceHost}) {
		t.Errorf("git = %+v, want host", m.Packages["git"])
	}
}

func TestValidateErrors(t *testing.T) {
	var nilManifest *Manifest
	assertValidateError(t, nilManifest, "manifest is nil")
	assertValidateError(t, &Manifest{Version: 2, Packages: map[string]Package{}}, "unsupported manifest version")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{"": {Source: SourceIsolated}}}, "package name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{"   ": {Source: SourceHost}}}, "package name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{"jq": {Source: "global"}}}, "invalid source")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{"jq": {}}}, "invalid source")
}

func TestLoadErrors(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), FileName)
	if _, err := Load(missingPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load(missing) error = %v, want os.ErrNotExist", err)
	}

	malformedPath := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(malformedPath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := Load(malformedPath); err == nil || !strings.Contains(err.Error(), "parsing manifest") {
		t.Fatalf("Load(malformed) error = %v, want parsing error", err)
	}

	invalidSourcePath := filepath.Join(t.TempDir(), FileName)
	raw := `{"version": 1, "packages": {"jq": {"source": "invalid"}}}`
	if err := os.WriteFile(invalidSourcePath, []byte(raw), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := Load(invalidSourcePath); err == nil || !strings.Contains(err.Error(), "invalid source") {
		t.Fatalf("Load(invalid source) error = %v, want invalid source error", err)
	}
}
