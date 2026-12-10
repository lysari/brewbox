package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	if m.Packages["jq"] != (Package{Source: SourceHost}) {
		t.Errorf("jq = %+v, want host", m.Packages["jq"])
	}
	if m.Packages["node"] != (Package{Source: SourceHost, Version: "22"}) {
		t.Errorf("node = %+v, want host v22", m.Packages["node"])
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
	assertValidateError(t, &Manifest{Version: CurrentVersion, Mode: "paranoid", Packages: map[string]Package{}}, "invalid manifest mode")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Env: map[string]string{"": "val"}}, "env variable name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Env: map[string]string{"   ": "val"}}, "env variable name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Env: map[string]string{"FOO=BAR": "val"}}, "cannot contain '=' or whitespace")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Env: map[string]string{"FOO BAR": "val"}}, "cannot contain '=' or whitespace")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"": {"echo hi"}}}, "script name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"  ": {"echo hi"}}}, "script name cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"test": nil}}, "command cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"test": {}}}, "command cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"test": {""}}}, "command cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"test": {" \t\n "}}}, "command cannot be empty")
	assertValidateError(t, &Manifest{Version: CurrentVersion, Packages: map[string]Package{}, Scripts: map[string]Script{"test": {"echo ok", "  "}}}, "command cannot be empty")
}

func TestSaveAndLoadEnvAndScriptsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	want := Default("demo")
	want.Env = map[string]string{
		"APP_ENV":   "development",
		"EMPTY_VAL": "",
	}
	want.Scripts = map[string]Script{
		"init_hook": {"echo ready"},
		"test":      {"go test ./..."},
		"lan":       {"echo step1", "echo step2"},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() failed: %v", err)
	}
	rawJSON := string(rawBytes)
	if !strings.Contains(rawJSON, `"init_hook": "echo ready"`) {
		t.Errorf("single-command script did not marshal as JSON string:\n%s", rawJSON)
	}
	if !strings.Contains(rawJSON, "\"lan\": [\n") {
		t.Errorf("multi-command script did not marshal as JSON array:\n%s", rawJSON)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if len(got.Env) != len(want.Env) {
		t.Fatalf("len(Env) = %d, want %d", len(got.Env), len(want.Env))
	}
	for k, v := range want.Env {
		if gotVal, ok := got.Env[k]; !ok || gotVal != v {
			t.Errorf("Env[%q] = (%q, %v), want (%q, true)", k, gotVal, ok, v)
		}
	}

	if len(got.Scripts) != len(want.Scripts) {
		t.Fatalf("len(Scripts) = %d, want %d", len(got.Scripts), len(want.Scripts))
	}
	for k, v := range want.Scripts {
		if gotVal, ok := got.Scripts[k]; !ok || !slices.Equal(gotVal, v) {
			t.Errorf("Scripts[%q] = (%q, %v), want (%q, true)", k, gotVal, ok, v)
		}
	}
}

func TestLoadScriptFormatsAndErrors(t *testing.T) {
	validPath := filepath.Join(t.TempDir(), FileName)
	validRaw := `{
  "version": 1,
  "packages": {},
  "scripts": {
    "single": "echo hi",
    "lan": ["echo one", "echo two"]
  }
}`
	if err := os.WriteFile(validPath, []byte(validRaw), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	m, err := Load(validPath)
	if err != nil {
		t.Fatalf("Load(valid scripts) failed: %v", err)
	}
	if !slices.Equal(m.Scripts["single"], Script{"echo hi"}) {
		t.Errorf("Scripts[single] = %q, want [echo hi]", m.Scripts["single"])
	}
	if !slices.Equal(m.Scripts["lan"], Script{"echo one", "echo two"}) {
		t.Errorf("Scripts[lan] = %q, want [echo one echo two]", m.Scripts["lan"])
	}

	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": 123}}`, "script must be a string or an array of strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": {"cmd": "echo hi"}}}`, "script must be a string or an array of strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": null}}`, "script must be a string or an array of strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": true}}`, "script must be a string or an array of strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": ["echo ok", 42]}}`, "script array entries must be strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": ["echo ok", null]}}`, "script array entries must be strings")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": []}}`, "command cannot be empty")
	assertLoadError(t, `{"version": 1, "packages": {}, "scripts": {"bad": ["echo ok", "   "]}}`, "command cannot be empty")
}

func assertLoadError(t *testing.T, rawJSON, wantSub string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte(rawJSON), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), wantSub) {
		t.Fatalf("Load(%s) error = %v, want substring %q", rawJSON, err, wantSub)
	}
}

func TestManifestMode(t *testing.T) {
	var nilManifest *Manifest
	if got := nilManifest.EffectiveMode(); got != ModeStrict {
		t.Errorf("nil.EffectiveMode() = %q, want %q", got, ModeStrict)
	}

	omitted := Default("demo")
	if omitted.Mode != "" {
		t.Errorf("Default().Mode = %q, want empty", omitted.Mode)
	}
	if got := omitted.EffectiveMode(); got != ModeStrict {
		t.Errorf("omitted.EffectiveMode() = %q, want %q", got, ModeStrict)
	}

	relaxedPath := filepath.Join(t.TempDir(), FileName)
	relaxedWant := Default("demo")
	relaxedWant.Mode = ModeRelaxed
	if err := Save(relaxedPath, relaxedWant); err != nil {
		t.Fatalf("Save(mode=relaxed) failed: %v", err)
	}
	relaxedGot, err := Load(relaxedPath)
	if err != nil {
		t.Fatalf("Load(mode=relaxed) failed: %v", err)
	}
	if relaxedGot.Mode != ModeRelaxed || relaxedGot.EffectiveMode() != ModeRelaxed {
		t.Errorf("loaded mode = (%q, %q), want (%q, %q)", relaxedGot.Mode, relaxedGot.EffectiveMode(), ModeRelaxed, ModeRelaxed)
	}

	strictPath := filepath.Join(t.TempDir(), FileName)
	strictWant := Default("demo")
	strictWant.Mode = ModeStrict
	if err := Save(strictPath, strictWant); err != nil {
		t.Fatalf("Save(mode=strict) failed: %v", err)
	}
	strictGot, err := Load(strictPath)
	if err != nil {
		t.Fatalf("Load(mode=strict) failed: %v", err)
	}
	if strictGot.Mode != ModeStrict || strictGot.EffectiveMode() != ModeStrict {
		t.Errorf("loaded mode = (%q, %q), want (%q, %q)", strictGot.Mode, strictGot.EffectiveMode(), ModeStrict, ModeStrict)
	}

	invalidPath := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(invalidPath, []byte(`{"version": 1, "mode": "sandbox", "packages": {}}`), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := Load(invalidPath); err == nil || !strings.Contains(err.Error(), "invalid manifest mode") {
		t.Fatalf("Load(invalid mode) error = %v, want invalid manifest mode error", err)
	}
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

func TestGlobalPath(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	got, err := GlobalPath()
	if err != nil {
		t.Fatalf("GlobalPath() with XDG_CONFIG_HOME failed: %v", err)
	}
	want := filepath.Join(xdgDir, "brewbox", FileName)
	if got != want {
		t.Errorf("GlobalPath() = %q, want %q", got, want)
	}

	homeDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", homeDir)
	gotHome, err := GlobalPath()
	if err != nil {
		t.Fatalf("GlobalPath() without XDG_CONFIG_HOME failed: %v", err)
	}
	wantHome := filepath.Join(homeDir, ".config", "brewbox", FileName)
	if gotHome != wantHome {
		t.Errorf("GlobalPath() fallback = %q, want %q", gotHome, wantHome)
	}
}

func TestLoadOptional(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), FileName)
	m, err := LoadOptional(missingPath)
	if err != nil || m != nil {
		t.Fatalf("LoadOptional(missing) = (%+v, %v), want (nil, nil)", m, err)
	}

	validPath := filepath.Join(t.TempDir(), FileName)
	want := Default("global-demo")
	want.Packages["jq"] = Package{Source: SourceIsolated}
	if err := Save(validPath, want); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}
	got, err := LoadOptional(validPath)
	if err != nil {
		t.Fatalf("LoadOptional(valid) failed: %v", err)
	}
	if got == nil || got.Name != "global-demo" || got.Packages["jq"] != (Package{Source: SourceIsolated}) {
		t.Fatalf("LoadOptional(valid) = %+v, want %+v", got, want)
	}

	malformedPath := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(malformedPath, []byte("{bad json"), 0o644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := LoadOptional(malformedPath); err == nil || !strings.Contains(err.Error(), "parsing manifest") {
		t.Fatalf("LoadOptional(malformed) error = %v, want parsing error", err)
	}
}

func TestMerge(t *testing.T) {
	base := &Manifest{
		Version: CurrentVersion,
		Name:    "global",
		Mode:    ModeStrict,
		Packages: map[string]Package{
			"jq":  {Source: SourceIsolated},
			"git": {Source: SourceHost},
		},
		Env: map[string]string{
			"SHARED":   "from-global",
			"CONFLICT": "global-val",
		},
		Scripts: map[string]Script{
			"fmt":  {"gofmt -w ."},
			"test": {"echo global-step1", "echo global-step2"},
		},
	}
	override := &Manifest{
		Version: CurrentVersion,
		Name:    "project-app",
		Packages: map[string]Package{
			"jq":   {Source: SourceHost},
			"node": {Source: SourceIsolated, Version: "22"},
		},
		Env: map[string]string{
			"CONFLICT": "project-val",
			"LOCAL":    "1",
		},
		Scripts: map[string]Script{
			"test":  {"go test ./..."},
			"build": {"go vet ./...", "go build ./..."},
		},
	}

	merged := Merge(base, override)
	if merged.Version != CurrentVersion || merged.Name != "project-app" {
		t.Errorf("merged header = {Version:%d Name:%q}, want {Version:%d Name:%q}", merged.Version, merged.Name, CurrentVersion, "project-app")
	}
	if merged.Mode != ModeStrict {
		t.Errorf("merged.Mode = %q, want %q (inherited from base when override is empty)", merged.Mode, ModeStrict)
	}
	if len(merged.Packages) != 3 ||
		merged.Packages["jq"] != (Package{Source: SourceHost}) ||
		merged.Packages["git"] != (Package{Source: SourceHost}) ||
		merged.Packages["node"] != (Package{Source: SourceIsolated, Version: "22"}) {
		t.Errorf("merged.Packages = %+v, unexpected entries", merged.Packages)
	}
	if merged.Env["SHARED"] != "from-global" || merged.Env["CONFLICT"] != "project-val" || merged.Env["LOCAL"] != "1" {
		t.Errorf("merged.Env = %+v, unexpected entries", merged.Env)
	}
	if !slices.Equal(merged.Scripts["fmt"], Script{"gofmt -w ."}) ||
		!slices.Equal(merged.Scripts["test"], Script{"go test ./..."}) ||
		!slices.Equal(merged.Scripts["build"], Script{"go vet ./...", "go build ./..."}) {
		t.Errorf("merged.Scripts = %+v, unexpected entries", merged.Scripts)
	}

	override.Mode = ModeRelaxed
	modeMerged := Merge(base, override)
	if modeMerged.Mode != ModeRelaxed {
		t.Errorf("modeMerged.Mode = %q, want %q", modeMerged.Mode, ModeRelaxed)
	}

	merged.Packages["rg"] = Package{Source: SourceIsolated}
	merged.Env["MUTATED"] = "yes"
	merged.Scripts["mutated"] = Script{"true"}
	merged.Scripts["fmt"][0] = "mutated-base"
	merged.Scripts["build"][0] = "mutated-override"
	if _, ok := base.Packages["rg"]; ok {
		t.Errorf("base.Packages was mutated")
	}
	if _, ok := override.Packages["rg"]; ok {
		t.Errorf("override.Packages was mutated")
	}
	if _, ok := base.Env["MUTATED"]; ok {
		t.Errorf("base.Env was mutated")
	}
	if _, ok := override.Env["MUTATED"]; ok {
		t.Errorf("override.Env was mutated")
	}
	if _, ok := base.Scripts["mutated"]; ok {
		t.Errorf("base.Scripts was mutated")
	}
	if _, ok := override.Scripts["mutated"]; ok {
		t.Errorf("override.Scripts was mutated")
	}
	if base.Scripts["fmt"][0] != "gofmt -w ." {
		t.Errorf("base.Scripts[fmt] slice was mutated: %q", base.Scripts["fmt"])
	}
	if override.Scripts["build"][0] != "go vet ./..." {
		t.Errorf("override.Scripts[build] slice was mutated: %q", override.Scripts["build"])
	}

	nilBaseMerged := Merge(nil, override)
	if nilBaseMerged == nil || nilBaseMerged.Name != "project-app" || nilBaseMerged.Packages["node"] != (Package{Source: SourceIsolated, Version: "22"}) {
		t.Errorf("Merge(nil, override) = %+v, unexpected result", nilBaseMerged)
	}
	nilBaseMerged.Packages["extra"] = Package{Source: SourceHost}
	if _, ok := override.Packages["extra"]; ok {
		t.Errorf("Merge(nil, override) shared Packages map with override")
	}
}

func assertExampleManifest(t *testing.T, dir, wantMode string) {
	t.Helper()
	path := filepath.Join("..", "..", "examples", dir, FileName)
	m, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%s) failed: %v", path, err)
	}
	if m.EffectiveMode() != wantMode {
		t.Errorf("%s EffectiveMode() = %q, want %q", path, m.EffectiveMode(), wantMode)
	}
	if len(m.Packages) == 0 {
		t.Errorf("%s declared no packages", path)
	}
}

func TestExampleManifestsLoad(t *testing.T) {
	assertExampleManifest(t, "hybrid", ModeStrict)
	assertExampleManifest(t, "node", ModeStrict)
	assertExampleManifest(t, "python", ModeStrict)
}
