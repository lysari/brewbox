package runtime

import (
	"errors"
	"testing"
)

func TestParseVersion(t *testing.T) {
	tests := []struct {
		raw     string
		want    Version
		wantErr bool
	}{
		{raw: "8.3", want: Version{Major: 8, Minor: 3, Patch: 0}},
		{raw: "8.3.12", want: Version{Major: 8, Minor: 3, Patch: 12}},
		{raw: "22", want: Version{Major: 22, Minor: 0, Patch: 0}},
		{raw: "v20.11.0", want: Version{Major: 20, Minor: 11, Patch: 0}},
		{raw: "V3.12.1", want: Version{Major: 3, Minor: 12, Patch: 1}},
		{raw: "3.12.1-rc1", want: Version{Major: 3, Minor: 12, Patch: 1}},
		{raw: "", wantErr: true},
		{raw: "abc", wantErr: true},
		{raw: "1.2.3.4", wantErr: true},
		{raw: "-1.0.0", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseVersion(tc.raw)
		if tc.wantErr {
			if !errors.Is(err, ErrInvalidConstraint) {
				t.Errorf("ParseVersion(%q) err = %v, want ErrInvalidConstraint", tc.raw, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseVersion(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseVersion(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestConstraintMatch(t *testing.T) {
	tests := []struct {
		constraint string
		version    string
		want       bool
	}{
		// Exact constraints
		{"8.3", "8.3.0", true},
		{"8.3", "8.3.12", true},
		{"8.3", "8.4.0", false},
		{"8.3.12", "8.3.12", true},
		{"8.3.12", "8.3.11", false},
		{"22", "22.5.0", true},
		{"22", "23.0.0", false},
		{"v20.11.0", "20.11.0", true},

		// Caret constraints
		{"^8.3", "8.3.0", true},
		{"^8.3", "8.4.1", true},
		{"^8.3", "8.2.9", false},
		{"^8.3", "9.0.0", false},
		{"^20.10", "20.11.0", true},
		{"^20.10", "20.9.9", false},
		{"^20.10", "21.0.0", false},
		{"^0.2.3", "0.2.5", true},
		{"^0.2.3", "0.3.0", false},

		// Tilde & PEP 440 compatible release
		{"~8.3.0", "8.3.15", true},
		{"~8.3.0", "8.4.0", false},
		{"~3.12", "3.12.4", true},
		{"~3.12", "3.13.0", false},
		{"~=3.11", "3.12.0", true},
		{"~=3.11", "4.0.0", false},
		{"~=3.11.2", "3.11.9", true},
		{"~=3.11.2", "3.12.0", false},

		// Comparators & ranges
		{">=8.2", "8.2.0", true},
		{">=8.2", "8.1.99", false},
		{"<8.4", "8.3.99", true},
		{"<8.4", "8.4.0", false},
		{">=3.11,<3.13", "3.11.0", true},
		{">=3.11,<3.13", "3.12.5", true},
		{">=3.11,<3.13", "3.13.0", false},
		{">=8.2 <8.4", "8.3.1", true},
		{">=8.2 <8.4", "8.4.0", false},
		{">=3.10,!=3.11.*", "3.11.5", false},
		{">=3.10,!=3.11.*", "3.12.0", true},

		// OR branches (|| and single |)
		{"^8.2 || ^8.3", "8.3.5", true},
		{"^8.2 || ^8.3", "8.1.0", false},
		{"^8.1|^8.2", "8.2.10", true},
		{"18.x || 20.x", "20.14.0", true},
		{"18.x || 20.x", "22.0.0", false},
	}

	for _, tc := range tests {
		c, err := ParseConstraint(tc.constraint)
		if err != nil {
			t.Errorf("ParseConstraint(%q) unexpected error: %v", tc.constraint, err)
			continue
		}
		v, err := ParseVersion(tc.version)
		if err != nil {
			t.Errorf("ParseVersion(%q) unexpected error: %v", tc.version, err)
			continue
		}
		if got := c.Match(v); got != tc.want {
			t.Errorf("Constraint(%q).Match(%q) = %v, want %v", tc.constraint, tc.version, got, tc.want)
		}
	}
}

func TestConstraintMatchSeries(t *testing.T) {
	tests := []struct {
		constraint string
		major      int
		minor      int
		hasMinor   bool
		want       bool
	}{
		{"8.3.12", 8, 3, true, true},
		{"8.3.12", 8, 4, true, false},
		{">=8.3.5", 8, 3, true, true},
		{">=8.3.5", 8, 2, true, false},
		{"<8.3.0", 8, 3, true, false},
		{"<8.3.0", 8, 2, true, true},
		{"^20.10.0", 20, 0, false, true},
		{"^20.10.0", 22, 0, false, false},
		{">=3.11,<3.13", 3, 12, true, true},
		{">=3.11,<3.13", 3, 13, true, false},
	}

	for _, tc := range tests {
		c, err := ParseConstraint(tc.constraint)
		if err != nil {
			t.Errorf("ParseConstraint(%q) unexpected error: %v", tc.constraint, err)
			continue
		}
		if got := c.MatchSeries(tc.major, tc.minor, tc.hasMinor); got != tc.want {
			t.Errorf("Constraint(%q).MatchSeries(%d,%d,%v) = %v, want %v",
				tc.constraint, tc.major, tc.minor, tc.hasMinor, got, tc.want)
		}
	}
}

func TestParseConstraintErrors(t *testing.T) {
	invalid := []string{"", "   ", "^", ">=abc", "8.2 || "}
	for _, raw := range invalid {
		if _, err := ParseConstraint(raw); !errors.Is(err, ErrInvalidConstraint) {
			t.Errorf("ParseConstraint(%q) err = %v, want ErrInvalidConstraint", raw, err)
		}
	}
}
