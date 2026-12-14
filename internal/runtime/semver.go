package runtime

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Version struct {
	Major int
	Minor int
	Patch int
}

func (v Version) Compare(other Version) int {
	if v.Major != other.Major {
		if v.Major < other.Major {
			return -1
		}
		return 1
	}
	if v.Minor != other.Minor {
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != other.Patch {
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return 0
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

type parsedVersion struct {
	version   Version
	precision int
}

func ParseVersion(raw string) (Version, error) {
	pv, err := parseVersionWithPrecision(raw)
	if err != nil {
		return Version{}, err
	}
	return pv.version, nil
}

func parseVersionWithPrecision(raw string) (parsedVersion, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return parsedVersion{}, fmt.Errorf("%w: empty version", ErrInvalidConstraint)
	}

	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return parsedVersion{}, fmt.Errorf("%w: too many version segments in %q", ErrInvalidConstraint, raw)
	}

	var nums [3]int
	precision := 0
	for i, part := range parts {
		if part == "*" || part == "x" || part == "X" {
			break
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return parsedVersion{}, fmt.Errorf("%w: invalid version %q", ErrInvalidConstraint, raw)
		}
		nums[i] = n
		precision++
	}
	if precision == 0 {
		return parsedVersion{}, fmt.Errorf("%w: invalid version %q", ErrInvalidConstraint, raw)
	}

	return parsedVersion{
		version:   Version{Major: nums[0], Minor: nums[1], Patch: nums[2]},
		precision: precision,
	}, nil
}

// versionInterval represents [low, high) in Version space; high == maxVersion means unbounded.
type versionInterval struct {
	low  Version
	high Version
}

var maxVersion = Version{Major: math.MaxInt, Minor: math.MaxInt, Patch: math.MaxInt}

func (iv versionInterval) contains(v Version) bool {
	return v.Compare(iv.low) >= 0 && v.Compare(iv.high) < 0
}

func (iv versionInterval) intersect(other versionInterval) (versionInterval, bool) {
	lo := iv.low
	if other.low.Compare(lo) > 0 {
		lo = other.low
	}
	hi := iv.high
	if other.high.Compare(hi) < 0 {
		hi = other.high
	}
	if lo.Compare(hi) >= 0 {
		return versionInterval{}, false
	}
	return versionInterval{low: lo, high: hi}, true
}

type andClause struct {
	interval versionInterval
	excluded []versionInterval
}

func (a andClause) match(v Version) bool {
	if !a.interval.contains(v) {
		return false
	}
	for _, ex := range a.excluded {
		if ex.contains(v) {
			return false
		}
	}
	return true
}

func (a andClause) matchInterval(series versionInterval) bool {
	overlap, ok := a.interval.intersect(series)
	if !ok {
		return false
	}
	for _, ex := range a.excluded {
		// Reject only when an exclusion covers the entire remaining overlap.
		if ex.low.Compare(overlap.low) <= 0 && ex.high.Compare(overlap.high) >= 0 {
			return false
		}
	}
	return true
}

type Constraint struct {
	raw     string
	clauses []andClause
}

func ParseConstraint(raw string) (Constraint, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Constraint{}, fmt.Errorf("%w: empty constraint", ErrInvalidConstraint)
	}

	branches := splitOrBranches(trimmed)
	clauses := make([]andClause, 0, len(branches))
	for _, branch := range branches {
		clause, err := parseAndClause(branch)
		if err != nil {
			return Constraint{}, err
		}
		clauses = append(clauses, clause)
	}
	return Constraint{raw: trimmed, clauses: clauses}, nil
}

func (c Constraint) String() string {
	return c.raw
}

func (c Constraint) Match(v Version) bool {
	for _, clause := range c.clauses {
		if clause.match(v) {
			return true
		}
	}
	return false
}

// MatchSeries reports whether any version in major.minor.x (when hasMinor is true)
// or major.x.x (when hasMinor is false) satisfies the constraint.
func (c Constraint) MatchSeries(major, minor int, hasMinor bool) bool {
	series := versionInterval{
		low:  Version{Major: major, Minor: 0, Patch: 0},
		high: Version{Major: major + 1, Minor: 0, Patch: 0},
	}
	if hasMinor {
		series = versionInterval{
			low:  Version{Major: major, Minor: minor, Patch: 0},
			high: Version{Major: major, Minor: minor + 1, Patch: 0},
		}
	}
	for _, clause := range c.clauses {
		if clause.matchInterval(series) {
			return true
		}
	}
	return false
}

func splitOrBranches(s string) []string {
	var branches []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '|' {
			branches = append(branches, strings.TrimSpace(cur.String()))
			cur.Reset()
			if i+1 < len(s) && s[i+1] == '|' {
				i++
			}
			continue
		}
		cur.WriteByte(s[i])
	}
	branches = append(branches, strings.TrimSpace(cur.String()))
	return branches
}

func parseAndClause(branch string) (andClause, error) {
	tokens := tokenizeComparators(branch)
	if len(tokens) == 0 {
		return andClause{}, fmt.Errorf("%w: empty branch in %q", ErrInvalidConstraint, branch)
	}

	clause := andClause{
		interval: versionInterval{low: Version{}, high: maxVersion},
	}
	for _, tok := range tokens {
		if err := applyComparator(&clause, tok); err != nil {
			return andClause{}, err
		}
	}
	return clause, nil
}

func tokenizeComparators(branch string) []string {
	cleaned := strings.ReplaceAll(branch, ",", " ")
	fields := strings.Fields(cleaned)
	tokens := make([]string, 0, len(fields))

	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		switch tok {
		case ">=", "<=", ">", "<", "=", "==", "!=", "^", "~", "~=":
			if i+1 < len(fields) {
				tok += fields[i+1]
				i++
			}
		}
		tokens = append(tokens, tok)
	}
	return tokens
}

func applyComparator(clause *andClause, tok string) error {
	if tok == "*" || tok == "x" || tok == "X" {
		return nil
	}

	op, verStr := splitOperator(tok)
	pv, err := parseVersionWithPrecision(verStr)
	if err != nil {
		return err
	}

	if op == "!=" {
		clause.excluded = append(clause.excluded, buildExactInterval(pv))
		return nil
	}

	iv := buildComparatorInterval(op, pv)
	merged, ok := clause.interval.intersect(iv)
	if !ok {
		clause.interval = versionInterval{low: maxVersion, high: maxVersion}
		return nil
	}
	clause.interval = merged
	return nil
}

func splitOperator(tok string) (string, string) {
	if len(tok) >= 2 {
		switch tok[:2] {
		case ">=", "<=", "==", "!=", "~=":
			return tok[:2], strings.TrimSpace(tok[2:])
		}
	}
	if len(tok) >= 1 {
		switch tok[:1] {
		case ">", "<", "=", "^", "~":
			return tok[:1], strings.TrimSpace(tok[1:])
		}
	}
	return "=", tok
}

func buildComparatorInterval(op string, pv parsedVersion) versionInterval {
	v := pv.version
	switch op {
	case ">=":
		return versionInterval{low: v, high: maxVersion}
	case ">":
		return versionInterval{low: advanceVersion(pv), high: maxVersion}
	case "<=":
		return versionInterval{low: Version{}, high: advanceVersion(pv)}
	case "<":
		return versionInterval{low: Version{}, high: v}
	case "^":
		return buildCaretInterval(pv)
	case "~":
		return buildTildeInterval(pv)
	case "~=":
		return buildCompatibleReleaseInterval(pv)
	default:
		return buildExactInterval(pv)
	}
}

func buildExactInterval(pv parsedVersion) versionInterval {
	return versionInterval{
		low:  pv.version,
		high: advanceVersion(pv),
	}
}

func advanceVersion(pv parsedVersion) Version {
	v := pv.version
	switch pv.precision {
	case 1:
		return Version{Major: v.Major + 1}
	case 2:
		return Version{Major: v.Major, Minor: v.Minor + 1}
	default:
		return Version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}
	}
}

func buildCaretInterval(pv parsedVersion) versionInterval {
	v := pv.version
	if v.Major > 0 {
		return versionInterval{low: v, high: Version{Major: v.Major + 1}}
	}
	if v.Minor > 0 || pv.precision == 2 {
		return versionInterval{low: v, high: Version{Major: 0, Minor: v.Minor + 1}}
	}
	if pv.precision == 1 {
		return versionInterval{low: v, high: Version{Major: 1}}
	}
	return versionInterval{low: v, high: Version{Major: 0, Minor: 0, Patch: v.Patch + 1}}
}

func buildTildeInterval(pv parsedVersion) versionInterval {
	v := pv.version
	if pv.precision == 1 {
		return versionInterval{low: v, high: Version{Major: v.Major + 1}}
	}
	return versionInterval{low: v, high: Version{Major: v.Major, Minor: v.Minor + 1}}
}

// buildCompatibleReleaseInterval implements PEP 440 ~= (e.g. ~=3.11 means >=3.11,<4.0; ~=3.11.2 means >=3.11.2,<3.12).
func buildCompatibleReleaseInterval(pv parsedVersion) versionInterval {
	v := pv.version
	if pv.precision <= 2 {
		return versionInterval{low: v, high: Version{Major: v.Major + 1}}
	}
	return versionInterval{low: v, high: Version{Major: v.Major, Minor: v.Minor + 1}}
}
