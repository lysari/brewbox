package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPHPMatchesCommand(t *testing.T) {
	d := PHPDetector{}
	for _, cmd := range []string{"php", "composer", "laravel", "artisan", "phpunit", "pest", "pint", "phpstan", "symfony", "wp", "/usr/local/bin/laravel"} {
		if !d.MatchesCommand(cmd) {
			t.Errorf("PHPDetector.MatchesCommand(%q) = false, want true", cmd)
		}
	}
	for _, cmd := range []string{"node", "python", "git", ""} {
		if d.MatchesCommand(cmd) {
			t.Errorf("PHPDetector.MatchesCommand(%q) = true, want false", cmd)
		}
	}
}

func TestPHPDetectPreflightProjectFiles(t *testing.T) {
	d := PHPDetector{}

	t.Run("php-version file takes precedence over composer.json", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, ".php-version"), "8.3.12\n")
		writeTestFile(t, filepath.Join(dir, "composer.json"), `{"require": {"php": "^8.2"}}`)

		req, err := d.DetectPreflight(dir, "php", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Runtime != "php" || req.Constraint != "8.3.12" {
			t.Fatalf("DetectPreflight() = %+v, want php 8.3.12", req)
		}
	})

	t.Run("composer.json require.php", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "composer.json"), `{"name": "app/demo", "require": {"php": "^8.2 || ^8.3"}}`)

		req, err := d.DetectPreflight(dir, "composer", "")
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "^8.2 || ^8.3" {
			t.Fatalf("DetectPreflight() = %+v, want ^8.2 || ^8.3", req)
		}
	})

	t.Run("malformed composer.json returns error", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "composer.json"), `{not valid json`)

		if _, err := d.DetectPreflight(dir, "composer", ""); err == nil {
			t.Fatal("DetectPreflight() expected error for malformed composer.json, got nil")
		}
	})

	t.Run("no files returns nil", func(t *testing.T) {
		req, err := d.DetectPreflight(t.TempDir(), "php", "")
		if err != nil {
			t.Fatalf("DetectPreflight() unexpected error: %v", err)
		}
		if req != nil {
			t.Fatalf("DetectPreflight() = %+v, want nil", req)
		}
	})
}

func TestPHPDetectPreflightGlobalComposerCLI(t *testing.T) {
	d := PHPDetector{}

	t.Run("symlinked laravel installer resolves package composer.json", func(t *testing.T) {
		root := t.TempDir()
		pkgDir := filepath.Join(root, ".composer", "vendor", "laravel", "installer")
		binDir := filepath.Join(root, ".composer", "vendor", "bin")
		targetBin := filepath.Join(pkgDir, "bin", "laravel")
		symlinkBin := filepath.Join(binDir, "laravel")

		writeTestFile(t, filepath.Join(pkgDir, "composer.json"), `{"name": "laravel/installer", "require": {"php": "^8.2"}}`)
		writeTestFile(t, targetBin, "#!/usr/bin/env php\n")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.Symlink(targetBin, symlinkBin); err != nil {
			t.Fatalf("Symlink: %v", err)
		}

		req, err := d.DetectPreflight(t.TempDir(), "laravel", symlinkBin)
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != "^8.2" {
			t.Fatalf("DetectPreflight() = %+v, want php ^8.2", req)
		}
	})

	t.Run("script inside vendor/bin falls back to parent composer.json", func(t *testing.T) {
		root := t.TempDir()
		composerHome := filepath.Join(root, ".composer")
		binPath := filepath.Join(composerHome, "vendor", "bin", "pint")

		writeTestFile(t, filepath.Join(composerHome, "composer.json"), `{"require": {"php": ">=8.3"}}`)
		writeTestFile(t, binPath, "#!/usr/bin/env php\n")

		req, err := d.DetectPreflight(t.TempDir(), "pint", binPath)
		if err != nil {
			t.Fatalf("DetectPreflight() error: %v", err)
		}
		if req == nil || req.Constraint != ">=8.3" {
			t.Fatalf("DetectPreflight() = %+v, want php >=8.3", req)
		}
	})
}

func TestPHPDetectFromOutput(t *testing.T) {
	d := PHPDetector{}

	tests := []struct {
		name           string
		output         string
		wantConstraint string
		wantMatch      bool
	}{
		{
			name: "laravel new composer version mismatch",
			output: `Creating a "laravel/laravel" project at "./example-app"
Problem 1
  - laravel/framework[v12.0.0, ..., v12.3.0] require php ^8.3 -> your php version (8.2.20) does not satisfy that requirement.`,
			wantConstraint: "^8.3",
			wantMatch:      true,
		},
		{
			name:           "root composer.json requires php",
			output:         `Root composer.json requires php ^8.2 but your php version (8.1.27) does not satisfy that requirement.`,
			wantConstraint: "^8.2",
			wantMatch:      true,
		},
		{
			name:           "composer platform check error",
			output:         `Composer detected issues in your platform: Your Composer dependencies require a PHP version ">= 8.3.0". You are running 8.2.15.`,
			wantConstraint: ">= 8.3.0",
			wantMatch:      true,
		},
		{
			name:           "direct php arrow mismatch",
			output:         `  - php >=8.2 <8.4 -> your php version (8.1.0) does not satisfy that requirement.`,
			wantConstraint: ">=8.2 <8.4",
			wantMatch:      true,
		},
		{
			name:      "unrelated output",
			output:    `Segmentation fault`,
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
			if req.Runtime != "php" || req.Constraint != tc.wantConstraint {
				t.Errorf("DetectFromOutput() = %+v, want runtime=php constraint=%q", req, tc.wantConstraint)
			}
		})
	}
}

func TestPHPResolveFormula(t *testing.T) {
	d := PHPDetector{}

	tests := []struct {
		name       string
		constraint string
		installed  []string
		want       string
		wantErr    error
	}{
		{
			name:       "prefers newest matching installed formula",
			constraint: "^8.2",
			installed:  []string{"php@8.1", "php@8.2", "php@8.3"},
			want:       "php@8.3",
		},
		{
			name:       "respects exact minor constraint among installed",
			constraint: "8.2.15",
			installed:  []string{"php@8.2", "php@8.3", "php@8.4"},
			want:       "php@8.2",
		},
		{
			name:       "falls back to standard Homebrew formula when none installed",
			constraint: "~8.3.0",
			installed:  []string{"php@8.1"},
			want:       "php@8.3",
		},
		{
			name:       "matches unversioned installed php when appropriate",
			constraint: ">=8.4",
			installed:  []string{"php"},
			want:       "php",
		},
		{
			name:       "empty constraint returns ErrInvalidConstraint",
			constraint: "",
			wantErr:    ErrInvalidConstraint,
		},
		{
			name:       "unsupported version returns ErrNoMatchingFormula",
			constraint: ">=9.0",
			installed:  []string{"php@8.3"},
			wantErr:    ErrNoMatchingFormula,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := d.ResolveFormula(Requirement{Runtime: "php", Constraint: tc.constraint}, tc.installed)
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

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}
