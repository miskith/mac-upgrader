package semver

import (
	"testing"

	"github.com/miskith/mac-upgrader/internal/core"
)

func TestParse(t *testing.T) {
	tests := []struct {
		raw   string
		ok    bool
		major int
		minor int
		patch int
		rev   int
		pre   string
	}{
		{"1.2.3", true, 1, 2, 3, 0, ""},
		{"v2.10.4", true, 2, 10, 4, 0, ""},
		{"1.2.3_2", true, 1, 2, 3, 2, ""},
		{"3.12", true, 3, 12, 0, 0, ""},
		{"1.4.0-rc.1", true, 1, 4, 0, 0, "rc.1"},
		{"2026.12.1,9876", true, 2026, 12, 1, 0, ""},
		{"1.2.3+build.4", true, 1, 2, 3, 0, ""},
		{"latest", false, 0, 0, 0, 0, ""},
		{"HEAD", false, 0, 0, 0, 0, ""},
		{"1abc.2def", false, 0, 0, 0, 0, ""},
		{"1.0.0 <2.0.0", false, 0, 0, 0, 0, ""},
		{"", false, 0, 0, 0, 0, ""},
	}

	for _, tc := range tests {
		v, ok := Parse(tc.raw)
		if ok != tc.ok {
			t.Errorf("Parse(%q) ok = %v, want %v", tc.raw, ok, tc.ok)
			continue
		}
		if !ok {
			continue
		}
		if v.Major != tc.major || v.Minor != tc.minor || v.Patch != tc.patch || v.Revision != tc.rev || v.Prerelease != tc.pre {
			t.Errorf("Parse(%q) = %+v, want %d.%d.%d_%d-%s", tc.raw, v, tc.major, tc.minor, tc.patch, tc.rev, tc.pre)
		}
	}
}

func TestClassifyBump(t *testing.T) {
	tests := []struct {
		cur  string
		lat  string
		want core.BumpType
	}{
		{"1.2.3", "2.0.0", core.BumpMajor},
		{"0.9.5", "1.0.0", core.BumpMajor},
		{"0.13.15", "0.14.0", core.BumpMinor},
		{"1.2.3", "1.3.0", core.BumpMinor},
		{"1.2.3", "1.2.4", core.BumpPatch},
		{"1.2.3", "1.2.3_1", core.BumpPatch},
		{"1.2.3-rc.1", "1.2.3", core.BumpPatch},
		{"1.2.3-rc.2", "1.2.3-rc.10", core.BumpPatch},
		{"1.2.3", "1.2.3", core.BumpUnknown},
		{"latest", "latest", core.BumpUnknown},
		{"2.0.0", "1.9.0", core.BumpUnknown},
		{"1.2.4", "1.2.3_1", core.BumpUnknown},
		{"1.2.3-rc.2", "1.2.3-rc.1", core.BumpUnknown},
	}

	for _, tc := range tests {
		got := ClassifyBump(tc.cur, tc.lat)
		if got != tc.want {
			t.Errorf("ClassifyBump(%q, %q) = %s, want %s", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestCompare(t *testing.T) {
	a, _ := Parse("1.2.3-rc.1")
	b, _ := Parse("1.2.3")
	if Compare(a, b) >= 0 {
		t.Fatalf("expected prerelease %v < stable %v", a, b)
	}
	c, _ := Parse("1.2.4")
	if Compare(b, c) >= 0 {
		t.Fatalf("expected %v < %v", b, c)
	}
}
