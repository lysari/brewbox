package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const phpRuntimeName = "php"

var phpCommands = map[string]struct{}{
	"php":      {},
	"composer": {},
	"laravel":  {},
	"artisan":  {},
	"phpunit":  {},
	"pest":     {},
	"pint":     {},
	"phpstan":  {},
	"symfony":  {},
	"wp":       {},
}

var phpFallbackFormulas = []string{
	"php@8.4",
	"php@8.3",
	"php@8.2",
	"php@8.1",
	"php@8.0",
}

var phpOutputPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)requires\s+php\s+([^\n\r]+?)\s*(?:->|\bbut\b)\s*your\s+php\s+version\s*\([^)]*\)\s*does\s+not\s+satisfy`),
	regexp.MustCompile(`(?i)Your\s+Composer\s+dependencies\s+require\s+a\s+PHP\s+version\s+"([^"]+)"`),
	regexp.MustCompile(`(?i)\bphp\s+([^\n\r]+?)\s*->\s*your\s+php\s+version\s*\([^)]*\)\s*does\s+not\s+satisfy`),
}

type PHPDetector struct{}

func (PHPDetector) Name() string {
	return phpRuntimeName
}

func (PHPDetector) MatchesCommand(cmdName string) bool {
	_, ok := phpCommands[extractCommandName(cmdName)]
	return ok
}

func (PHPDetector) DetectPreflight(dir, _ string, resolvedCmdPath string) (*Requirement, error) {
	if dir != "" {
		versionFile := filepath.Join(dir, ".php-version")
		if constraint, ok, err := readFirstVersionLine(versionFile); err != nil {
			return nil, err
		} else if ok {
			return &Requirement{
				Runtime:    phpRuntimeName,
				Constraint: constraint,
				Source:     versionFile,
			}, nil
		}

		composerPath := filepath.Join(dir, "composer.json")
		if constraint, ok, err := readComposerPHPRequirement(composerPath); err != nil {
			return nil, err
		} else if ok {
			return &Requirement{
				Runtime:    phpRuntimeName,
				Constraint: constraint,
				Source:     composerPath,
			}, nil
		}
	}

	if resolvedCmdPath != "" {
		return detectComposerGlobalCLI(resolvedCmdPath)
	}
	return nil, nil
}

func (PHPDetector) DetectFromOutput(output string) (*Requirement, bool) {
	for _, re := range phpOutputPatterns {
		matches := re.FindStringSubmatch(output)
		if len(matches) < 2 {
			continue
		}
		constraint := strings.TrimSpace(matches[1])
		if _, err := ParseConstraint(constraint); err != nil {
			continue
		}
		return &Requirement{
			Runtime:    phpRuntimeName,
			Constraint: constraint,
			Source:     "stderr",
		}, true
	}
	return nil, false
}

func (PHPDetector) ResolveFormula(req Requirement, installedFormulas []string) (string, error) {
	return resolveFromFormulas(req.Constraint, installedFormulas, phpFallbackFormulas, parsePHPFormula)
}

type composerManifest struct {
	Require map[string]string `json:"require"`
}

func readComposerPHPRequirement(path string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading %s: %w", path, err)
	}

	var manifest composerManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", false, fmt.Errorf("parsing %s: %w", path, err)
	}

	constraint := strings.TrimSpace(manifest.Require["php"])
	if constraint == "" {
		return "", false, nil
	}
	return constraint, true, nil
}

func detectComposerGlobalCLI(resolvedCmdPath string) (*Requirement, error) {
	cleanPath := filepath.Clean(resolvedCmdPath)
	realPath, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		realPath = cleanPath
	}

	candidates := findComposerPathsForCLI(cleanPath, realPath)
	for _, composerPath := range candidates {
		constraint, ok, err := readComposerPHPRequirement(composerPath)
		if err != nil {
			return nil, err
		}
		if ok {
			return &Requirement{
				Runtime:    phpRuntimeName,
				Constraint: constraint,
				Source:     composerPath,
			}, nil
		}
	}
	return nil, nil
}

// findComposerPathsForCLI returns candidate composer.json paths for a Composer-installed binary,
// checking the package's own composer.json inside vendor/<org>/<pkg> before falling back to vendor/../composer.json.
func findComposerPathsForCLI(cleanPath, realPath string) []string {
	var paths []string
	seen := map[string]struct{}{}
	add := func(p string) {
		p = filepath.Clean(p)
		if _, exists := seen[p]; exists {
			return
		}
		seen[p] = struct{}{}
		paths = append(paths, p)
	}
	collect := func(candidate string) {
		vendorDir, rel, ok := splitAtVendorDir(candidate)
		if !ok {
			return
		}
		segments := strings.Split(rel, string(filepath.Separator))
		if len(segments) >= 2 && segments[0] != "bin" {
			pkgRoot := filepath.Join(vendorDir, segments[0], segments[1])
			add(filepath.Join(pkgRoot, "composer.json"))
		}
		add(filepath.Join(filepath.Dir(vendorDir), "composer.json"))
	}

	collect(realPath)
	collect(cleanPath)
	return paths
}

func splitAtVendorDir(path string) (vendorDir, rel string, ok bool) {
	parts := strings.Split(filepath.Clean(path), string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "vendor" {
			continue
		}
		if i+1 >= len(parts) {
			return "", "", false
		}
		vendorDir = strings.Join(parts[:i+1], string(filepath.Separator))
		if strings.HasPrefix(path, string(filepath.Separator)) && !strings.HasPrefix(vendorDir, string(filepath.Separator)) {
			vendorDir = string(filepath.Separator) + vendorDir
		}
		rel = strings.Join(parts[i+1:], string(filepath.Separator))
		return vendorDir, rel, true
	}
	return "", "", false
}

func parsePHPFormula(name string) (formulaCandidate, bool) {
	if name == "php" {
		return formulaCandidate{
			name:     "php",
			major:    8,
			minor:    4,
			hasMinor: true,
			explicit: false,
		}, true
	}
	verStr, ok := strings.CutPrefix(name, "php@")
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
