package cli

import (
	"bytes"
	"strings"
	"testing"
)

func assertRun(t *testing.T, args []string, wantCode int) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	if code != wantCode {
		t.Fatalf("Run(%v) exited with %d, want %d (stdout=%q stderr=%q)", args, code, wantCode, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func assertHelpOutput(t *testing.T, args []string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) wrote unexpected stderr: %q", args, stderr)
	}
	if stdout != usageText {
		t.Errorf("Run(%v) stdout = %q, want usageText", args, stdout)
	}
}

func assertVersionOutput(t *testing.T, args []string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) wrote unexpected stderr: %q", args, stderr)
	}
	want := "brewbox " + Version + "\n"
	if stdout != want {
		t.Errorf("Run(%v) stdout = %q, want %q", args, stdout, want)
	}
}

func assertStubOutput(t *testing.T, name, wantUsage string) {
	t.Helper()
	stdout, stderr := assertRun(t, []string{name}, 1)
	if stdout != "" {
		t.Fatalf("Run(%q) wrote unexpected stdout: %q", name, stdout)
	}
	if !strings.Contains(stderr, "not implemented yet") || !strings.Contains(stderr, wantUsage) {
		t.Errorf("Run(%q) stderr = %q, want status and usage %q", name, stderr, wantUsage)
	}

	helpOut, helpErr := assertRun(t, []string{name, "--help"}, 0)
	if helpErr != "" {
		t.Fatalf("Run(%q, --help) wrote unexpected stderr: %q", name, helpErr)
	}
	if !strings.Contains(helpOut, wantUsage) {
		t.Errorf("Run(%q, --help) stdout = %q, want usage %q", name, helpOut, wantUsage)
	}
}

func TestRunHelp(t *testing.T) {
	assertHelpOutput(t, nil)
	assertHelpOutput(t, []string{"--help"})
	assertHelpOutput(t, []string{"-h"})
	assertHelpOutput(t, []string{"help"})
}

func TestRunVersion(t *testing.T) {
	assertVersionOutput(t, []string{"--version"})
	assertVersionOutput(t, []string{"-v"})
	assertVersionOutput(t, []string{"version"})
}

func TestRunStubbedSubcommands(t *testing.T) {
	assertStubOutput(t, "init", "brewbox init")
	assertStubOutput(t, "add", "brewbox add <pkg> [--isolated|--host] [--version <v>]")
	assertStubOutput(t, "remove", "brewbox remove <pkg>")
	assertStubOutput(t, "install", "brewbox install")
	assertStubOutput(t, "shell", "brewbox shell")
	assertStubOutput(t, "run", "brewbox run -- <cmd>")
}

func TestRunUnknownCommand(t *testing.T) {
	stdout, stderr := assertRun(t, []string{"bogus"}, 2)
	if stdout != "" {
		t.Fatalf("Run(bogus) wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "unknown command") || !strings.Contains(stderr, "brewbox --help") {
		t.Errorf("Run(bogus) stderr = %q, want unknown command message and help hint", stderr)
	}

	flagOut, flagErr := assertRun(t, []string{"--unknown"}, 2)
	if flagOut != "" {
		t.Fatalf("Run(--unknown) wrote unexpected stdout: %q", flagOut)
	}
	if !strings.Contains(flagErr, "unknown command") || !strings.Contains(flagErr, "brewbox --help") {
		t.Errorf("Run(--unknown) stderr = %q, want unknown command message and help hint", flagErr)
	}
}
