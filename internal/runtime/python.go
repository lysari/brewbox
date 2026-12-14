package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const pythonRuntimeName = "python"

var pythonCommands = map[string]struct{}{
	"python":       {},
	"python3":      {},
	"pip":          {},
	"pip3":         {},
	"poetry":       {},
	"pytest":       {},
	"uv":           {},
	"pipenv":       {},
	"django-admin": {},
	"flask":        {},
}

var pythonFallbackFormulas = []string{
	"python@3.13",
	"python@3.12",
	"python@3.11",
	"python@3.10",
	"python@3.9",
}

var pythonOutputPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)requires\s+a\s+different\s+Python:[^\n\r]*?not\s+in\s+["']([^"']+)["']`),
	regexp.MustCompile(`(?i)Requires-Python\s+([<>~^=!0-9][<>~^=!0-9.xX*,| ]*)`),
	regexp.MustCompile(`(?i)Python\s+version[^\n\r]*?not\s+supported[^\n\r]*?\(([^)]+)\)`),
	regexp.MustCompile(`(?i)Python\s+version[^\n\r]*?not\s+supported[^\n\r]*?([<>~^=!][<>~^=!0-9.xX*,| ]*)`),
}

type PythonDetector struct{}

func (PythonDetector) Name() string {
	return pythonRuntimeName
}

func (PythonDetector) MatchesCommand(cmdName string) bool {
	_, ok := pythonCommands[extractCommandName(cmdName)]
	return ok
}

func (PythonDetector) DetectPreflight(dir, _, _ string) (*Requirement, error) {
	if dir == "" {
		return nil, nil
	}

	versionFile := filepath.Join(dir, ".python-version")
	if constraint, ok, err := readFirstVersionLine(versionFile); err != nil {
		return nil, err
	} else if ok {
		return &Requirement{
			Runtime:    pythonRuntimeName,
			Constraint: constraint,
			Source:     versionFile,
		}, nil
	}

	pyprojectPath := filepath.Join(dir, "pyproject.toml")
	if constraint, ok, err := readPyprojectPythonRequirement(pyprojectPath); err != nil {
		return nil, err
	} else if ok {
		return &Requirement{
			Runtime:    pythonRuntimeName,
			Constraint: constraint,
			Source:     pyprojectPath,
		}, nil
	}

	return nil, nil
}

func (PythonDetector) DetectFromOutput(output string) (*Requirement, bool) {
	for _, re := range pythonOutputPatterns {
		matches := re.FindStringSubmatch(output)
		if len(matches) < 2 {
			continue
		}
		constraint := strings.TrimSpace(matches[1])
		constraint = strings.TrimRight(constraint, ".,")
		if _, err := ParseConstraint(constraint); err != nil {
			continue
		}
		return &Requirement{
			Runtime:    pythonRuntimeName,
			Constraint: constraint,
			Source:     "stderr",
		}, true
	}
	return nil, false
}

func (PythonDetector) ResolveFormula(req Requirement, installedFormulas []string) (string, error) {
	return resolveFromFormulas(req.Constraint, installedFormulas, pythonFallbackFormulas, parsePythonFormula)
}

func readPyprojectPythonRequirement(path string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading %s: %w", path, err)
	}

	inProjectSection := false
	hasAnySection := false
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			hasAnySection = true
			section := strings.TrimSpace(strings.SplitN(trimmed, "#", 2)[0])
			inProjectSection = section == "[project]"
			continue
		}
		if hasAnySection && !inProjectSection {
			continue
		}
		key, rest, ok := strings.Cut(trimmed, "=")
		if !ok || strings.TrimSpace(key) != "requires-python" {
			continue
		}
		rawVal := strings.TrimSpace(rest)
		if len(rawVal) < 2 || (rawVal[0] != '"' && rawVal[0] != '\'') {
			return "", false, fmt.Errorf("parsing %s: %w: expected quoted string", path, ErrInvalidConstraint)
		}
		end := strings.IndexByte(rawVal[1:], rawVal[0])
		if end < 0 {
			return "", false, fmt.Errorf("parsing %s: %w: unterminated string", path, ErrInvalidConstraint)
		}
		value := strings.TrimSpace(rawVal[1 : 1+end])
		if value == "" {
			return "", false, nil
		}
		return value, true, nil
	}
	return "", false, nil
}

func parsePythonFormula(name string) (formulaCandidate, bool) {
	if name == "python" || name == "python3" {
		return formulaCandidate{
			name:     name,
			major:    3,
			minor:    13,
			hasMinor: true,
			explicit: false,
		}, true
	}
	verStr, ok := strings.CutPrefix(name, "python@")
	if !ok {
		return formulaCandidate{}, false
	}
	majorStr, minorStr, ok := strings.Cut(verStr, ".")
	if !ok {
		return formulaCandidate{}, false
	}
	major, err := strconv.Atoi(majorStr)
	if err != nil || major < 0 {
		return formulaCandidate{}, false
	}
	minor, err := strconv.Atoi(minorStr)
	if err != nil || minor < 0 {
		return formulaCandidate{}, false
	}
	return formulaCandidate{
		name:     name,
		major:    major,
		minor:    minor,
		hasMinor: true,
		explicit: true,
	}, true
}
