package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	ErrInvalidConstraint = errors.New("invalid version constraint")
	ErrNoMatchingFormula = errors.New("no matching Homebrew formula")
	ErrUnknownRuntime    = errors.New("unknown runtime")
)

type Requirement struct {
	Runtime    string
	Constraint string
	Source     string
}

type Detector interface {
	Name() string
	MatchesCommand(cmdName string) bool
	DetectPreflight(dir, cmdName, resolvedCmdPath string) (*Requirement, error)
	DetectFromOutput(output string) (*Requirement, bool)
	ResolveFormula(req Requirement, installedFormulas []string) (string, error)
}

type Registry struct {
	detectors []Detector
}

func DefaultDetectors() []Detector {
	return []Detector{
		PHPDetector{},
		NodeDetector{},
		PythonDetector{},
	}
}

func DefaultRegistry() *Registry {
	return NewRegistry(DefaultDetectors()...)
}

func NewRegistry(detectors ...Detector) *Registry {
	return &Registry{
		detectors: slices.Clone(detectors),
	}
}

func (r *Registry) Detector(name string) Detector {
	for _, d := range r.detectors {
		if d.Name() == name {
			return d
		}
	}
	return nil
}

func (r *Registry) DetectPreflight(dir, cmdName, resolvedCmdPath string) (*Requirement, error) {
	for _, d := range r.detectors {
		if !d.MatchesCommand(cmdName) {
			continue
		}
		req, err := d.DetectPreflight(dir, cmdName, resolvedCmdPath)
		if err != nil {
			return nil, err
		}
		if req != nil {
			return req, nil
		}
	}
	return nil, nil
}

func (r *Registry) DetectFromOutput(output string) (*Requirement, bool) {
	if strings.TrimSpace(output) == "" {
		return nil, false
	}
	for _, d := range r.detectors {
		if req, ok := d.DetectFromOutput(output); ok {
			return req, true
		}
	}
	return nil, false
}

func (r *Registry) ResolveFormula(req Requirement, installedFormulas []string) (string, error) {
	d := r.Detector(req.Runtime)
	if d == nil {
		return "", fmt.Errorf("%w: %s", ErrUnknownRuntime, req.Runtime)
	}
	return d.ResolveFormula(req, installedFormulas)
}

func extractCommandName(cmdName string) string {
	trimmed := strings.TrimSpace(cmdName)
	if trimmed == "" {
		return ""
	}
	return filepath.Base(trimmed)
}

// readFirstVersionLine returns the first non-empty, non-comment line from a version file.
// Missing files return ("", false, nil).
func readFirstVersionLine(path string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return trimmed, true, nil
	}
	return "", false, nil
}

type formulaCandidate struct {
	name     string
	major    int
	minor    int
	hasMinor bool
	explicit bool
}

func resolveFromFormulas(
	constraintStr string,
	installedFormulas []string,
	fallbackFormulas []string,
	parseFormula func(string) (formulaCandidate, bool),
) (string, error) {
	c, err := ParseConstraint(constraintStr)
	if err != nil {
		return "", err
	}

	if match, ok := findBestMatchingFormula(c, installedFormulas, parseFormula); ok {
		return match, nil
	}
	if match, ok := findBestMatchingFormula(c, fallbackFormulas, parseFormula); ok {
		return match, nil
	}
	return "", fmt.Errorf("%w for constraint %q", ErrNoMatchingFormula, constraintStr)
}

func findBestMatchingFormula(
	c Constraint,
	formulas []string,
	parseFormula func(string) (formulaCandidate, bool),
) (string, bool) {
	var best formulaCandidate
	found := false

	for _, f := range formulas {
		cand, ok := parseFormula(strings.TrimSpace(f))
		if !ok {
			continue
		}
		if !c.MatchSeries(cand.major, cand.minor, cand.hasMinor) {
			continue
		}
		isBetter := !found ||
			cand.major > best.major ||
			(cand.major == best.major && cand.minor > best.minor) ||
			(cand.major == best.major && cand.minor == best.minor && cand.explicit && !best.explicit)
		if isBetter {
			best = cand
			found = true
		}
	}
	if !found {
		return "", false
	}
	return best.name, true
}
