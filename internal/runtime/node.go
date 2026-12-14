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

const nodeRuntimeName = "node"

var nodeCommands = map[string]struct{}{
	"node":  {},
	"npm":   {},
	"npx":   {},
	"pnpm":  {},
	"yarn":  {},
	"bun":   {},
	"tsx":   {},
	"vite":  {},
	"next":  {},
	"nuxt":  {},
	"astro": {},
}

var nodeFallbackFormulas = []string{
	"node@24",
	"node@22",
	"node@20",
	"node@18",
}

var nodeLTSAliases = map[string]string{
	"lts/*":        "22",
	"lts/jod":      "22",
	"lts/iron":     "20",
	"lts/hydrogen": "18",
}

var nodeOutputPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?is)(?:EBADENGINE|Unsupported\s+engine).*?wanted:\s*\{\s*["']?node["']?\s*:\s*["']([^"']+)["']`),
	regexp.MustCompile(`(?i)requires\s+Node\.js\s+(?:version\s+)?([<>~^=!0-9vV][<>~^=!0-9.vVxX*,| ]*)`),
	regexp.MustCompile(`(?i)requires\s+a\s+Node(?:\.js)?\s+version\s+of\s+([<>~^=!0-9vV][<>~^=!0-9.vVxX*,| ]*)`),
}

type NodeDetector struct{}

func (NodeDetector) Name() string {
	return nodeRuntimeName
}

func (NodeDetector) MatchesCommand(cmdName string) bool {
	_, ok := nodeCommands[extractCommandName(cmdName)]
	return ok
}

func (NodeDetector) DetectPreflight(dir, _, _ string) (*Requirement, error) {
	if dir == "" {
		return nil, nil
	}

	nvmrcPath := filepath.Join(dir, ".nvmrc")
	if raw, ok, err := readFirstVersionLine(nvmrcPath); err != nil {
		return nil, err
	} else if ok {
		constraint := raw
		if mapped, isAlias := nodeLTSAliases[strings.ToLower(raw)]; isAlias {
			constraint = mapped
		}
		return &Requirement{
			Runtime:    nodeRuntimeName,
			Constraint: constraint,
			Source:     nvmrcPath,
		}, nil
	}

	nodeVersionPath := filepath.Join(dir, ".node-version")
	if raw, ok, err := readFirstVersionLine(nodeVersionPath); err != nil {
		return nil, err
	} else if ok {
		constraint := raw
		if mapped, isAlias := nodeLTSAliases[strings.ToLower(raw)]; isAlias {
			constraint = mapped
		}
		return &Requirement{
			Runtime:    nodeRuntimeName,
			Constraint: constraint,
			Source:     nodeVersionPath,
		}, nil
	}

	pkgPath := filepath.Join(dir, "package.json")
	if constraint, ok, err := readPackageJSONNodeRequirement(pkgPath); err != nil {
		return nil, err
	} else if ok {
		return &Requirement{
			Runtime:    nodeRuntimeName,
			Constraint: constraint,
			Source:     pkgPath,
		}, nil
	}

	return nil, nil
}

func (NodeDetector) DetectFromOutput(output string) (*Requirement, bool) {
	for _, re := range nodeOutputPatterns {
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
			Runtime:    nodeRuntimeName,
			Constraint: constraint,
			Source:     "stderr",
		}, true
	}
	return nil, false
}

func (NodeDetector) ResolveFormula(req Requirement, installedFormulas []string) (string, error) {
	return resolveFromFormulas(req.Constraint, installedFormulas, nodeFallbackFormulas, parseNodeFormula)
}

type packageJSONManifest struct {
	Engines map[string]string `json:"engines"`
}

func readPackageJSONNodeRequirement(path string) (string, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading %s: %w", path, err)
	}

	var manifest packageJSONManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", false, fmt.Errorf("parsing %s: %w", path, err)
	}

	constraint := strings.TrimSpace(manifest.Engines["node"])
	if constraint == "" {
		return "", false, nil
	}
	return constraint, true, nil
}

func parseNodeFormula(name string) (formulaCandidate, bool) {
	if name == "node" {
		return formulaCandidate{
			name:     "node",
			major:    24,
			hasMinor: false,
			explicit: false,
		}, true
	}
	verStr, ok := strings.CutPrefix(name, "node@")
	if !ok {
		return formulaCandidate{}, false
	}
	major, err := strconv.Atoi(verStr)
	if err != nil || major < 0 {
		return formulaCandidate{}, false
	}
	return formulaCandidate{
		name:     name,
		major:    major,
		hasMinor: false,
		explicit: true,
	}, true
}
