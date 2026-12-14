package runtime

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestPythonMatchesCommand(t *testing.T) {
	d := PythonDetector{}
	for _, cmd := range []string{"python", "python3", "pip", "pip3", "poetry", "pytest", "uv", "pipenv", "django-admin", "flask"} {
		if !d.MatchesCommand(cmd) {
			t.Errorf("PythonDetector.MatchesCommand(%q) = false, want true", cmd)
		}
	}
	for _, cmd := range []string{"php", "node", "npm", ""} {
		if d.MatchesCommand(cmd) {
			t.Errorf("PythonDetector.MatchesCommand(%q) = true, want false", cmd)
		}
	}
}

func TestPythonDetectPreflight(t *testing.T) {
	d := PythonDetector{}

	t.Run("python-version takes precedence over pyproject.toml", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".python-version"), "3.12.1\n")
		writeTestFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nrequires-python = \">=3.11\"\n")

		req, err := d.DetectPreflight(dir, "python3", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "3.12.1" {
			t.Fatalf("DetectPreflight() = %+v, want python 3.12.1", req)
		}
	})

	t.Run("pyproject.toml requires-python in project section", func(t *testing.T) {
		dir := t.TempDir()
		toml := `[build-system]
requires = ["hatchling"]

[project]
name = "demo"
requires-python = ">=3.11,<3.13" # supported range
`
		writeTestFile(t, filepath.Join(dir, "pyproject.toml"), toml)

		req, err := d.DetectPreflight(dir, "poetry", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != ">=3.11,<3.13" {
			t.Fatalf("DetectPreflight() = %+v, want >=3.11,<3.13", req)
		}
	})

	t.Run("malformed requires-python in pyproject.toml returns error", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nrequires-python = >=3.11\n")

		if _, err := d.DetectPreflight(dir, "pytest", ""); err == nil {
			t.Fatal("DetectPreflight() expected error for malformed pyproject.toml")
		}
	})
}

func TestPythonDetectFromOutput(t *testing.T) {
	d := PythonDetector{}

	tests := []struct {
		name           string
		output         string
		wantConstraint string
		wantMatch      bool
	}{
		{
			name:           "pip requires a different Python",
			output:         `ERROR: Package 'fastapi-cli' requires a different Python: 3.9.6 not in '>=3.11,<3.13'`,
			wantConstraint: ">=3.11,<3.13",
			wantMatch:      true,
		},
		{
			name:           "pip Requires-Python metadata line",
			output:         `ERROR: Ignored the following versions that require a different python version: 2.0.0 Requires-Python >=3.12`,
			wantConstraint: ">=3.12",
			wantMatch:      true,
		},
		{
			name:           "poetry Python version not supported",
			output:         `Current Python version (3.9.6) is not supported by the project (>=3.11,<3.13).`,
			wantConstraint: ">=3.11,<3.13",
			wantMatch:      true,
		},
		{
			name:      "unrelated output",
			output:    `ModuleNotFoundError: No module named 'requests'`,
			wantMatch: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, ok := d.DetectFromOutput(tc.output)
			if ok != tc.wantMatch {
				t.Fatalf("DetectFromOutput() ok = %v, want %v (req=%+v)", ok, tc.wantMatch, req)
			}
			if !tc.wantMatch {
				return
			}
			if req.Runtime != "python" || req.Constraint != tc.wantConstraint {
				t.Errorf("DetectFromOutput() = %+v, want runtime=python constraint=%q", req, tc.wantConstraint)
			}
		})
	}
}

func TestPythonResolveFormula(t *testing.T) {
	d := PythonDetector{}

	tests := []struct {
		name       string
		constraint string
		installed  []string
		want       string
		wantErr    error
	}{
		{
			name:       "prefers newest matching installed formula",
			constraint: ">=3.11,<3.13",
			installed:  []string{"python@3.10", "python@3.11", "python@3.12", "python@3.13"},
			want:       "python@3.12",
		},
		{
			name:       "falls back to standard Homebrew formula",
			constraint: "~3.11",
			installed:  []string{"python@3.13"},
			want:       "python@3.11",
		},
		{
			name:       "exact patch resolves to minor formula",
			constraint: "3.12.4",
			installed:  []string{"python@3.12", "python@3.13"},
			want:       "python@3.12",
		},
		{
			name:       "unsupported version returns ErrNoMatchingFormula",
			constraint: ">=3.99",
			installed:  []string{"python@3.12"},
			wantErr:    ErrNoMatchingFormula,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := d.ResolveFormula(Requirement{Runtime: "python", Constraint: tc.constraint}, tc.installed)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ResolveFormula() err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveFormula() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("ResolveFormula() = %q, want %q", got, tc.want)
			}
		})
	}
}
