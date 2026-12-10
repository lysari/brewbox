package lockfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brewbox/internal/manifest"
)

func assertValidateError(t *testing.T, lf *Lockfile, wantSub string) {
	t.Helper()
	err := lf.Validate()
	if err == nil {
		t.Fatalf("Validate() = nil, want error containing %q", wantSub)
	}
	if !strings.Contains(err.Error(), wantSub) {
		t.Errorf("Validate() error = %q, want substring %q", err.Error(), wantSub)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	want := &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {
				Formula:         "jq",
				Source:          manifest.SourceIsolated,
				ResolvedVersion: "1.7.1",
				Tap:             "homebrew/core",
				Bottles: map[string]Bottle{
					"arm64_sonoma": {
						URL:    "https://ghcr.io/v2/homebrew/core/jq/blobs/sha256:aaa",
						SHA256: "aaa",
					},
					"sonoma": {
						URL:    "https://ghcr.io/v2/homebrew/core/jq/blobs/sha256:bbb",
						SHA256: "bbb",
					},
				},
			},
			"node": {
				Formula:         "node@22",
				Source:          manifest.SourceIsolated,
				ResolvedVersion: "22.14.0",
				Tap:             "homebrew/core",
			},
			"git": {
				Formula:         "git",
				Source:          manifest.SourceHost,
				ResolvedVersion: "2.48.1",
				Tap:             "homebrew/core",
			},
		},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() failed: %v", err)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Errorf("saved lockfile missing trailing newline")
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if got.Version != want.Version {
		t.Fatalf("Version = %d, want %d", got.Version, want.Version)
	}
	if len(got.Packages) != len(want.Packages) {
		t.Fatalf("len(Packages) = %d, want %d", len(got.Packages), len(want.Packages))
	}
	jq := got.Packages["jq"]
	if jq.Formula != "jq" || jq.Source != manifest.SourceIsolated || jq.ResolvedVersion != "1.7.1" || jq.Tap != "homebrew/core" {
		t.Errorf("jq = %+v, want formula=jq isolated 1.7.1 homebrew/core", jq)
	}
	if len(jq.Bottles) != 2 || jq.Bottles["arm64_sonoma"].SHA256 != "aaa" || jq.Bottles["sonoma"].URL != "https://ghcr.io/v2/homebrew/core/jq/blobs/sha256:bbb" {
		t.Errorf("jq.Bottles = %+v, want 2 bottles", jq.Bottles)
	}
	if got.Packages["node"].Formula != "node@22" || got.Packages["git"].Source != manifest.SourceHost {
		t.Errorf("node/git = %+v / %+v", got.Packages["node"], got.Packages["git"])
	}
}

func TestSaveNilPackagesWritesEmptyMap(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := Save(path, &Lockfile{Version: CurrentVersion}); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if got.Packages == nil || len(got.Packages) != 0 {
		t.Fatalf("Packages = %#v, want non-nil empty map", got.Packages)
	}
}

func TestValidateErrors(t *testing.T) {
	var nilLock *Lockfile
	assertValidateError(t, nilLock, "lockfile is nil")
	assertValidateError(t, &Lockfile{Version: 2, Packages: map[string]LockedPackage{}}, "unsupported lockfile version")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"": {Formula: "jq", Source: manifest.SourceIsolated},
		},
	}, "package name cannot be empty")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {Formula: " ", Source: manifest.SourceIsolated},
		},
	}, "formula cannot be empty")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {Formula: "jq", Source: "global"},
		},
	}, "invalid source")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {
				Formula: "jq",
				Source:  manifest.SourceIsolated,
				Bottles: map[string]Bottle{
					"": {URL: "https://example.com", SHA256: "abc"},
				},
			},
		},
	}, "bottle platform cannot be empty")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {
				Formula: "jq",
				Source:  manifest.SourceIsolated,
				Bottles: map[string]Bottle{
					"arm64_sonoma": {URL: "", SHA256: "abc"},
				},
			},
		},
	}, "url cannot be empty")
	assertValidateError(t, &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq": {
				Formula: "jq",
				Source:  manifest.SourceIsolated,
				Bottles: map[string]Bottle{
					"arm64_sonoma": {URL: "https://example.com", SHA256: ""},
				},
			},
		},
	}, "sha256 cannot be empty")
}

func TestVerifySyncInSync(t *testing.T) {
	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq":          {Source: manifest.SourceIsolated},
			"node":        {Source: manifest.SourceIsolated, Version: "22"},
			"python@3.12": {Source: manifest.SourceHost, Version: "3.12"},
		},
	}
	lf := &Lockfile{
		Version: CurrentVersion,
		Packages: map[string]LockedPackage{
			"jq":          {Formula: "jq", Source: manifest.SourceIsolated},
			"node":        {Formula: "node@22", Source: manifest.SourceIsolated},
			"python@3.12": {Formula: "python@3.12", Source: manifest.SourceHost},
		},
	}

	if err := lf.VerifySync(m); err != nil {
		t.Fatalf("VerifySync() = %v, want nil", err)
	}
}

func TestVerifySyncMismatches(t *testing.T) {
	t.Run("missing package", func(t *testing.T) {
		m := &manifest.Manifest{
			Version: manifest.CurrentVersion,
			Packages: map[string]manifest.Package{
				"jq": {Source: manifest.SourceIsolated},
			},
		}
		lf := &Lockfile{Version: CurrentVersion, Packages: map[string]LockedPackage{}}

		err := lf.VerifySync(m)
		if err == nil {
			t.Fatal("VerifySync() = nil, want mismatch error")
		}
		if !strings.Contains(err.Error(), `package "jq" is in brewbox.json but missing from brewbox.lock`) ||
			!strings.Contains(err.Error(), `run "brewbox install" to update brewbox.lock`) {
			t.Errorf("VerifySync() error = %q", err.Error())
		}
	})

	t.Run("extra package", func(t *testing.T) {
		m := manifest.Default("app")
		lf := &Lockfile{
			Version: CurrentVersion,
			Packages: map[string]LockedPackage{
				"tree": {Formula: "tree", Source: manifest.SourceIsolated},
			},
		}

		err := lf.VerifySync(m)
		if err == nil {
			t.Fatal("VerifySync() = nil, want mismatch error")
		}
		if !strings.Contains(err.Error(), `package "tree" is in brewbox.lock but not in brewbox.json`) ||
			!strings.Contains(err.Error(), `run "brewbox install" to update brewbox.lock`) {
			t.Errorf("VerifySync() error = %q", err.Error())
		}
	})

	t.Run("changed source", func(t *testing.T) {
		m := &manifest.Manifest{
			Version: manifest.CurrentVersion,
			Packages: map[string]manifest.Package{
				"jq": {Source: manifest.SourceHost},
			},
		}
		lf := &Lockfile{
			Version: CurrentVersion,
			Packages: map[string]LockedPackage{
				"jq": {Formula: "jq", Source: manifest.SourceIsolated},
			},
		}

		err := lf.VerifySync(m)
		if err == nil {
			t.Fatal("VerifySync() = nil, want mismatch error")
		}
		if !strings.Contains(err.Error(), `package "jq" source mismatch`) {
			t.Errorf("VerifySync() error = %q", err.Error())
		}
	})

	t.Run("changed version or formula", func(t *testing.T) {
		m := &manifest.Manifest{
			Version: manifest.CurrentVersion,
			Packages: map[string]manifest.Package{
				"node": {Source: manifest.SourceIsolated, Version: "22"},
			},
		}
		lf := &Lockfile{
			Version: CurrentVersion,
			Packages: map[string]LockedPackage{
				"node": {Formula: "node@20", Source: manifest.SourceIsolated},
			},
		}

		err := lf.VerifySync(m)
		if err == nil {
			t.Fatal("VerifySync() = nil, want mismatch error")
		}
		if !strings.Contains(err.Error(), `package "node" formula mismatch`) {
			t.Errorf("VerifySync() error = %q", err.Error())
		}
	})
}
