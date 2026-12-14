package runtime

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestNodeMatchesCommand(t *testing.T) {
	d := NodeDetector{}
	for _, cmd := range []string{"node", "npm", "npx", "pnpm", "yarn", "bun", "tsx", "vite", "next", "nuxt", "astro"} {
		if !d.MatchesCommand(cmd) {
			t.Errorf("NodeDetector.MatchesCommand(%q) = false, want true", cmd)
		}
	}
	for _, cmd := range []string{"php", "python3", "composer", ""} {
		if d.MatchesCommand(cmd) {
			t.Errorf("NodeDetector.MatchesCommand(%q) = true, want false", cmd)
		}
	}
}

func TestNodeDetectPreflight(t *testing.T) {
	d := NodeDetector{}

	t.Run("nvmrc takes precedence and normalizes lts alias", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".nvmrc"), "lts/jod\n")
		writeTestFile(t, filepath.Join(dir, ".node-version"), "20.11.0\n")

		req, err := d.DetectPreflight(dir, "node", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "22" {
			t.Fatalf("DetectPreflight() = %+v, want node 22", req)
		}
	})

	t.Run("node-version file", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".node-version"), "v20.11.0\n")

		req, err := d.DetectPreflight(dir, "npx", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "v20.11.0" {
			t.Fatalf("DetectPreflight() = %+v, want v20.11.0", req)
		}
	})

	t.Run("package.json engines.node", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "package.json"), `{"name": "web", "engines": {"node": "^20.10 || >=22.0.0"}}`)

		req, err := d.DetectPreflight(dir, "npm", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "^20.10 || >=22.0.0" {
			t.Fatalf("DetectPreflight() = %+v, want ^20.10 || >=22.0.0", req)
		}
	})

	t.Run("malformed package.json returns error", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "package.json"), `{invalid`)

		if _, err := d.DetectPreflight(dir, "npm", ""); err == nil {
			t.Fatal("DetectPreflight() expected error for malformed package.json")
		}
	})
}

func TestNodeDetectFromOutput(t *testing.T) {
	d := NodeDetector{}

	tests := []struct {
		name           string
		output         string
		wantConstraint string
		wantMatch      bool
	}{
		{
			name: "npm EBADENGINE JSON style",
			output: `npm warn EBADENGINE Unsupported engine {
npm warn EBADENGINE   package: 'create-vite@6.0.0',
npm warn EBADENGINE   required: { node: '^18.0.0 || >=20.0.0' },
npm warn EBADENGINE   wanted: {"node":">=20.10.0"},
npm warn EBADENGINE   current: { node: 'v18.19.0', npm: '10.2.3' }
npm warn EBADENGINE }`,
			wantConstraint: ">=20.10.0",
			wantMatch:      true,
		},
		{
			name:           "Unsupported engine JS object style",
			output:         `Unsupported engine: wanted: { node: '^22.0.0' } (current: { node: '20.11.0' })`,
			wantConstraint: "^22.0.0",
			wantMatch:      true,
		},
		{
			name:           "requires Node.js pattern",
			output:         `Error: Astro requires Node.js >=20.12.0 to run. Current version is 18.17.0.`,
			wantConstraint: ">=20.12.0",
			wantMatch:      true,
		},
		{
			name:           "requires a Node version of pattern",
			output:         `This package requires a Node version of >=22.0.0 (detected v20.10.0).`,
			wantConstraint: ">=22.0.0",
			wantMatch:      true,
		},
		{
			name:      "unrelated stderr",
			output:    `ENOENT: no such file or directory`,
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
			if req.Runtime != "node" || req.Constraint != tc.wantConstraint {
				t.Errorf("DetectFromOutput() = %+v, want runtime=node constraint=%q", req, tc.wantConstraint)
			}
		})
	}
}

func TestNodeResolveFormula(t *testing.T) {
	d := NodeDetector{}

	tests := []struct {
		name       string
		constraint string
		installed  []string
		want       string
		wantErr    error
	}{
		{
			name:       "prefers newest matching installed formula",
			constraint: ">=20",
			installed:  []string{"node@18", "node@20", "node@22"},
			want:       "node@22",
		},
		{
			name:       "matches caret constraint on major series",
			constraint: "^20.10",
			installed:  []string{"node@20", "node@22"},
			want:       "node@20",
		},
		{
			name:       "falls back to standard Homebrew formula",
			constraint: "22",
			installed:  []string{"node@18"},
			want:       "node@22",
		},
		{
			name:       "unversioned installed node matches >=24",
			constraint: ">=24",
			installed:  []string{"node"},
			want:       "node",
		},
		{
			name:       "unsupported version returns ErrNoMatchingFormula",
			constraint: ">=30",
			installed:  []string{"node@22"},
			wantErr:    ErrNoMatchingFormula,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := d.ResolveFormula(Requirement{Runtime: "node", Constraint: tc.constraint}, tc.installed)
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
