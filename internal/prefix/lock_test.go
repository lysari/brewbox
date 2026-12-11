package prefix

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"brewbox/internal/lockfile"
	"brewbox/internal/manifest"
)

func TestResolveLockEmptyManifest(t *testing.T) {
	runner := &fakeRunner{}
	lf, err := newTestPrefix(t.TempDir(), runner).ResolveLock(context.Background(), manifest.Default("empty"))
	if err != nil {
		t.Fatalf("ResolveLock() failed: %v", err)
	}
	if lf.Version != lockfile.CurrentVersion || lf.Packages == nil || len(lf.Packages) != 0 {
		t.Fatalf("ResolveLock() = %+v, want v%d empty packages", lf, lockfile.CurrentVersion)
	}
	if len(runner.runs) != 0 {
		t.Errorf("expected no subprocess calls for empty manifest, got %d", len(runner.runs))
	}
}

func TestResolveLockSingleAndMultiPackage(t *testing.T) {
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "git", "jq", "node@22"}):
					return []byte(`{"formulae":[
						{
							"name":"jq",
							"full_name":"jq",
							"tap":"homebrew/core",
							"versions":{"stable":"1.7.1"},
							"bottle":{"stable":{"files":{
								"arm64_sonoma":{"cellar":":any","url":"https://ghcr.io/jq-arm64","sha256":"sha-jq-arm"},
								"sonoma":{"cellar":":any","url":"https://ghcr.io/jq-intel","sha256":"sha-jq-intel"}
							}}}
						},
						{
							"name":"node@22",
							"full_name":"node@22",
							"tap":"homebrew/core",
							"versions":{"stable":"22.14.0"},
							"bottle":{"stable":{"files":{
								"arm64_sonoma":{"cellar":":any","url":"https://ghcr.io/node-arm64","sha256":"sha-node-arm"}
							}}}
						},
						{
							"name":"git",
							"full_name":"git",
							"tap":"homebrew/core",
							"versions":{"stable":"2.48.1"},
							"bottle":{"stable":null}
						}
					]}`), nil
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"node": {Source: manifest.SourceIsolated, Version: "22"},
			"jq":   {Source: manifest.SourceIsolated},
			"git":  {Source: manifest.SourceHost},
		},
	}

	lf, err := newTestPrefix(t.TempDir(), runner).ResolveLock(context.Background(), m)
	if err != nil {
		t.Fatalf("ResolveLock() failed: %v", err)
	}
	if err := lf.Validate(); err != nil {
		t.Fatalf("Validate() failed: %v", err)
	}
	if err := lf.VerifySync(m); err != nil {
		t.Fatalf("VerifySync() failed: %v", err)
	}

	jq := lf.Packages["jq"]
	if jq.Formula != "jq" || jq.Source != manifest.SourceIsolated || jq.ResolvedVersion != "1.7.1" || jq.Tap != "homebrew/core" {
		t.Errorf("jq = %+v", jq)
	}
	if len(jq.Bottles) != 2 || jq.Bottles["arm64_sonoma"] != (lockfile.Bottle{URL: "https://ghcr.io/jq-arm64", SHA256: "sha-jq-arm"}) {
		t.Errorf("jq.Bottles = %+v", jq.Bottles)
	}

	node := lf.Packages["node"]
	if node.Formula != "node@22" || node.ResolvedVersion != "22.14.0" || len(node.Bottles) != 1 {
		t.Errorf("node = %+v", node)
	}

	git := lf.Packages["git"]
	if git.Formula != "git" || git.Source != manifest.SourceHost || git.ResolvedVersion != "2.48.1" || len(git.Bottles) != 0 {
		t.Errorf("git = %+v", git)
	}
}

func TestResolveLockPinnedAndMixedFormulas(t *testing.T) {
	t.Run("pinned only", func(t *testing.T) {
		dir := makeBootstrappedDir(t)
		prefixBrew := filepath.Join(dir, DirName, "bin", "brew")
		pinnedPath := filepath.Join(dir, DirName, TapDirName, "Formula", "jq@1.7.1.rb")
		if err := os.MkdirAll(filepath.Dir(pinnedPath), 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(pinnedPath, []byte("class JqAT171 < Formula\nend\n"), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}

		hostInfoCalled := false
		isolatedInfoCalled := false
		runner := &fakeRunner{
			onRun: func(cmd Command) ([]byte, error) {
				if cmd.Name == "/opt/homebrew/bin/brew" {
					switch {
					case slices.Equal(cmd.Args, []string{"--repository"}):
						return []byte("/opt/homebrew\n"), nil
					case slices.Equal(cmd.Args, []string{"--cache"}):
						return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
					case len(cmd.Args) > 0 && cmd.Args[0] == "info":
						hostInfoCalled = true
						return nil, errors.New("host brew info should not be called for pinned-only manifest")
					}
				}
				if cmd.Name == prefixBrew && slices.Equal(cmd.Args, []string{"info", "--json=v2", "brewbox/pinned/jq@1.7.1"}) {
					isolatedInfoCalled = true
					return []byte(`{"formulae":[{
						"name":"jq@1.7.1",
						"full_name":"brewbox/pinned/jq@1.7.1",
						"tap":"brewbox/pinned",
						"versions":{"stable":"1.7.1"},
						"bottle":{"stable":null}
					}]}`), nil
				}
				t.Fatalf("unexpected Run command: %+v", cmd)
				return nil, nil
			},
		}

		m := &manifest.Manifest{
			Version: manifest.CurrentVersion,
			Packages: map[string]manifest.Package{
				"jq": {Source: manifest.SourceIsolated, Version: "1.7.1"},
			},
		}

		lf, err := newTestPrefix(dir, runner).ResolveLock(context.Background(), m)
		if err != nil {
			t.Fatalf("ResolveLock() failed: %v", err)
		}
		if hostInfoCalled {
			t.Errorf("host brew info was called for pinned-only manifest")
		}
		if !isolatedInfoCalled {
			t.Errorf("isolated brew info was not called for pinned formula")
		}
		if err := lf.Validate(); err != nil {
			t.Fatalf("Validate() failed: %v", err)
		}
		if err := lf.VerifySync(m); err != nil {
			t.Fatalf("VerifySync() failed: %v", err)
		}
		got := lf.Packages["jq"]
		if got.Formula != "jq@1.7.1" || got.Source != manifest.SourceIsolated || got.ResolvedVersion != "1.7.1" || got.Tap != PinnedTapName {
			t.Errorf("jq = %+v", got)
		}
	})

	t.Run("mixed host and pinned", func(t *testing.T) {
		dir := makeBootstrappedDir(t)
		prefixBrew := filepath.Join(dir, DirName, "bin", "brew")
		pinnedPath := filepath.Join(dir, DirName, TapDirName, "Formula", "jq@1.7.1.rb")
		if err := os.MkdirAll(filepath.Dir(pinnedPath), 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(pinnedPath, []byte("class JqAT171 < Formula\nend\n"), 0o644); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}

		runner := &fakeRunner{
			onRun: func(cmd Command) ([]byte, error) {
				if cmd.Name == "/opt/homebrew/bin/brew" {
					switch {
					case slices.Equal(cmd.Args, []string{"--repository"}):
						return []byte("/opt/homebrew\n"), nil
					case slices.Equal(cmd.Args, []string{"--cache"}):
						return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
					case slices.Equal(cmd.Args, []string{"info", "--json=v2", "git"}):
						return []byte(`{"formulae":[{
							"name":"git",
							"full_name":"git",
							"tap":"homebrew/core",
							"versions":{"stable":"2.48.1"},
							"bottle":{"stable":null}
						}]}`), nil
					}
				}
				if cmd.Name == prefixBrew && slices.Equal(cmd.Args, []string{"info", "--json=v2", "brewbox/pinned/jq@1.7.1"}) {
					return []byte(`{"formulae":[{
						"name":"jq@1.7.1",
						"full_name":"brewbox/pinned/jq@1.7.1",
						"tap":"brewbox/pinned",
						"versions":{"stable":"1.7.1"},
						"bottle":{"stable":null}
					}]}`), nil
				}
				t.Fatalf("unexpected Run command: %+v", cmd)
				return nil, nil
			},
		}

		m := &manifest.Manifest{
			Version: manifest.CurrentVersion,
			Packages: map[string]manifest.Package{
				"git": {Source: manifest.SourceHost},
				"jq":  {Source: manifest.SourceIsolated, Version: "1.7.1"},
			},
		}

		lf, err := newTestPrefix(dir, runner).ResolveLock(context.Background(), m)
		if err != nil {
			t.Fatalf("ResolveLock() failed: %v", err)
		}
		if err := lf.Validate(); err != nil {
			t.Fatalf("Validate() failed: %v", err)
		}
		if err := lf.VerifySync(m); err != nil {
			t.Fatalf("VerifySync() failed: %v", err)
		}
		if got := lf.Packages["git"]; got.Formula != "git" || got.ResolvedVersion != "2.48.1" || got.Tap != "homebrew/core" {
			t.Errorf("git = %+v", got)
		}
		if got := lf.Packages["jq"]; got.Formula != "jq@1.7.1" || got.ResolvedVersion != "1.7.1" || got.Tap != PinnedTapName {
			t.Errorf("jq = %+v", got)
		}
	})
}

func TestResolveLockBrewInfoError(t *testing.T) {
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq"}):
					return nil, errors.New("brew info failed")
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq": {Source: manifest.SourceIsolated},
		},
	}

	_, err := newTestPrefix(t.TempDir(), runner).ResolveLock(context.Background(), m)
	if err == nil {
		t.Fatal("ResolveLock() = nil, want error")
	}
	if !strings.Contains(err.Error(), "querying formula info for lockfile") || !strings.Contains(err.Error(), "brew info failed") {
		t.Errorf("ResolveLock() error = %q", err.Error())
	}
}

func TestVerifyLockedBottlesEmpty(t *testing.T) {
	runner := &fakeRunner{}
	lf := &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}
	if err := newTestPrefix(t.TempDir(), runner).VerifyLockedBottles(context.Background(), lf); err != nil {
		t.Fatalf("VerifyLockedBottles() failed: %v", err)
	}
	if len(runner.runs) != 0 {
		t.Errorf("expected no subprocess calls for empty lockfile, got %d", len(runner.runs))
	}
}

func TestVerifyLockedBottlesMatchAndMismatch(t *testing.T) {
	wantPlatform := "sonoma"
	if runtime.GOARCH == "arm64" {
		wantPlatform = "arm64_sonoma"
	}

	makeRunner := func(armSHA, intelSHA string) *fakeRunner {
		return &fakeRunner{
			onRun: func(cmd Command) ([]byte, error) {
				if cmd.Name == "/opt/homebrew/bin/brew" {
					switch {
					case slices.Equal(cmd.Args, []string{"--repository"}):
						return []byte("/opt/homebrew\n"), nil
					case slices.Equal(cmd.Args, []string{"--cache"}):
						return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
					case slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq"}):
						return []byte(`{"formulae":[{
							"name":"jq",
							"full_name":"jq",
							"tap":"homebrew/core",
							"versions":{"stable":"1.7.1"},
							"bottle":{"stable":{"files":{
								"arm64_sonoma":{"cellar":":any","url":"https://ghcr.io/jq-arm64","sha256":"` + armSHA + `"},
								"sonoma":{"cellar":":any","url":"https://ghcr.io/jq-intel","sha256":"` + intelSHA + `"}
							}}}
						}]}`), nil
					}
				}
				t.Fatalf("unexpected Run command: %+v", cmd)
				return nil, nil
			},
		}
	}

	lf := &lockfile.Lockfile{
		Version: lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{
			"jq": {
				Formula:         "jq",
				Source:          manifest.SourceIsolated,
				ResolvedVersion: "1.7.1",
				Tap:             "homebrew/core",
				Bottles: map[string]lockfile.Bottle{
					"arm64_sonoma": {URL: "https://ghcr.io/jq-arm64", SHA256: "sha-arm-expected"},
					"sonoma":       {URL: "https://ghcr.io/jq-intel", SHA256: "sha-intel-expected"},
				},
			},
		},
	}

	if err := newTestPrefix(t.TempDir(), makeRunner("sha-arm-expected", "sha-intel-expected")).VerifyLockedBottles(context.Background(), lf); err != nil {
		t.Fatalf("VerifyLockedBottles(matching) failed: %v", err)
	}

	err := newTestPrefix(t.TempDir(), makeRunner("sha-arm-actual", "sha-intel-actual")).VerifyLockedBottles(context.Background(), lf)
	if err == nil {
		t.Fatal("VerifyLockedBottles(mismatched) = nil, want error")
	}
	wantExpected := "sha-intel-expected"
	wantActual := "sha-intel-actual"
	if runtime.GOARCH == "arm64" {
		wantExpected = "sha-arm-expected"
		wantActual = "sha-arm-actual"
	}
	msg := err.Error()
	if !strings.Contains(msg, "jq") || !strings.Contains(msg, wantPlatform) || !strings.Contains(msg, wantExpected) || !strings.Contains(msg, wantActual) || !strings.Contains(msg, `run "brewbox update jq" to refresh brewbox.lock`) {
		t.Errorf("VerifyLockedBottles(mismatched) error = %q", msg)
	}
}

func makeBootstrappedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	brewPath := filepath.Join(dir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(brew) failed: %v", err)
	}
	return dir
}

func TestUpdateAllIsolatedAndHostNote(t *testing.T) {
	dir := makeBootstrappedDir(t)
	prefixBrew := filepath.Join(dir, DirName, "bin", "brew")

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "git", "jq", "node@22"}):
					return []byte(`{"formulae":[
						{"name":"git","full_name":"git","tap":"homebrew/core","versions":{"stable":"2.49.0"}},
						{"name":"jq","full_name":"jq","tap":"homebrew/core","versions":{"stable":"1.7.2"}},
						{"name":"node@22","full_name":"node@22","tap":"homebrew/core","versions":{"stable":"22.15.0"}}
					]}`), nil
				}
			}
			if cmd.Name == prefixBrew && len(cmd.Args) == 3 && cmd.Args[0] == "list" && cmd.Args[1] == "--formula" {
				return []byte(cmd.Args[2] + "\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq":   {Source: manifest.SourceIsolated},
			"node": {Source: manifest.SourceIsolated, Version: "22"},
			"git":  {Source: manifest.SourceHost},
		},
	}

	var out bytes.Buffer
	lf, err := newTestPrefix(dir, runner).Update(context.Background(), m, nil, &out)
	if err != nil {
		t.Fatalf("Update() failed: %v", err)
	}

	if len(runner.streams) != 2 {
		t.Fatalf("stream calls = %d, want 2 (%+v)", len(runner.streams), runner.streams)
	}
	if runner.streams[0].Name != prefixBrew || !slices.Equal(runner.streams[0].Args, []string{"upgrade", "--formula", "jq"}) {
		t.Errorf("streams[0] = %+v, want upgrade jq", runner.streams[0])
	}
	if runner.streams[1].Name != prefixBrew || !slices.Equal(runner.streams[1].Args, []string{"upgrade", "--formula", "node@22"}) {
		t.Errorf("streams[1] = %+v, want upgrade node@22", runner.streams[1])
	}

	gotOut := out.String()
	if !strings.Contains(gotOut, "Upgrading jq in .brewbox/...") || !strings.Contains(gotOut, "Upgrading node@22 in .brewbox/...") {
		t.Errorf("Update() output = %q, want upgrade lines", gotOut)
	}
	if !strings.Contains(gotOut, `git is a host package; upgrade it on the host with "brew upgrade git"`) {
		t.Errorf("Update() output = %q, want host upgrade note", gotOut)
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.2" || lf.Packages["node"].ResolvedVersion != "22.15.0" || lf.Packages["git"].ResolvedVersion != "2.49.0" {
		t.Errorf("refreshed lockfile = %+v", lf.Packages)
	}
}

func TestUpdateSingleTargetAndNotInstalledFallback(t *testing.T) {
	dir := makeBootstrappedDir(t)
	prefixBrew := filepath.Join(dir, DirName, "bin", "brew")

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"deps", "jq"}):
					return []byte(""), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq"}):
					return []byte(`{"formulae":[{"name":"jq","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":":any"},"sequoia":{"cellar":":any"}}}}}]}`), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq", "node@22"}):
					return []byte(`{"formulae":[
						{"name":"jq","full_name":"jq","tap":"homebrew/core","versions":{"stable":"1.7.2"}},
						{"name":"node@22","full_name":"node@22","tap":"homebrew/core","versions":{"stable":"22.15.0"}}
					]}`), nil
				}
			}
			if cmd.Name == prefixBrew && slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}) {
				return nil, errors.New("not installed")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq":   {Source: manifest.SourceIsolated},
			"node": {Source: manifest.SourceIsolated, Version: "22"},
		},
	}

	var out bytes.Buffer
	lf, err := newTestPrefix(dir, runner).Update(context.Background(), m, []string{"jq", "jq"}, &out)
	if err != nil {
		t.Fatalf("Update(jq) failed: %v", err)
	}

	if len(runner.streams) != 1 {
		t.Fatalf("stream calls = %d, want 1 (%+v)", len(runner.streams), runner.streams)
	}
	if runner.streams[0].Name != prefixBrew || !slices.Equal(runner.streams[0].Args, []string{"install", "--formula", "--yes", "jq"}) {
		t.Errorf("streams[0] = %+v, want install fallback for jq", runner.streams[0])
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.2" || lf.Packages["node"].ResolvedVersion != "22.15.0" {
		t.Errorf("refreshed lockfile = %+v", lf.Packages)
	}
}

func TestUpdateUnknownTargetFailsBeforeRunningCommands(t *testing.T) {
	runner := &fakeRunner{}
	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq": {Source: manifest.SourceIsolated},
		},
	}

	var out bytes.Buffer
	_, err := newTestPrefix(t.TempDir(), runner).Update(context.Background(), m, []string{"jq", "unknown"}, &out)
	if err == nil {
		t.Fatal("Update(unknown) = nil, want error")
	}
	if !strings.Contains(err.Error(), `package "unknown" is not in brewbox.json`) {
		t.Errorf("Update(unknown) error = %q", err.Error())
	}
	if len(runner.runs) != 0 || len(runner.streams) != 0 || len(runner.pipes) != 0 {
		t.Errorf("expected no subprocess calls on unknown target, got runs=%d streams=%d pipes=%d", len(runner.runs), len(runner.streams), len(runner.pipes))
	}
}
