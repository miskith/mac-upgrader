package semver

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/miskith/mac-upgrader/internal/core"
)

// Version is a pragmatic version representation supporting SemVer, CalVer,
// Homebrew revisions (1.2.3_1), and macOS cask build tags (1.2.3,4567).
type Version struct {
	Major      int
	Minor      int
	Patch      int
	Revision   int
	Prerelease string
	Raw        string
}

// Parse parses a version string into its numeric components.
func Parse(raw string) (Version, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Version{}, false
	}

	// Handle version strings like "v1.2.3" or "V1.2.3".
	s = strings.TrimLeft(s, "vV")

	// Reject non-version sentinel values.
	lower := strings.ToLower(s)
	if lower == "latest" || lower == "head" || lower == "unknown" || lower == "nightly" {
		return Version{}, false
	}

	v := Version{Raw: raw}

	// Strip cask comma/colon build suffixes like "1.2.3,4567" or "1.2.3:4567".
	if idx := strings.IndexAny(s, ",:"); idx >= 0 {
		s = s[:idx]
	}

	// Strip build metadata (+...).
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}

	// Capture prerelease (-alpha.1, -rc.2).
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		v.Prerelease = s[idx+1:]
		s = s[:idx]
	}

	// Capture Homebrew revision (_1, _2).
	if idx := strings.IndexByte(s, '_'); idx >= 0 {
		rev, err := parseStrictUint(s[idx+1:])
		if err != nil {
			return Version{}, false
		}
		v.Revision = rev
		s = s[:idx]
	}

	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return Version{}, false
	}

	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := parseStrictUint(p)
		if err != nil {
			return Version{}, false
		}
		nums[i] = n
	}

	v.Major = nums[0]
	if len(nums) >= 2 {
		v.Minor = nums[1]
	}
	if len(nums) >= 3 {
		v.Patch = nums[2]
	}
	if len(nums) == 4 && v.Revision == 0 {
		v.Revision = nums[3]
	}

	return v, true
}

func parseStrictUint(s string) (int, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, strconv.ErrSyntax
		}
	}
	return strconv.Atoi(s)
}

// Compare returns -1 if a < b, 0 if a == b, and 1 if a > b.
func Compare(a, b Version) int {
	if c := cmp.Compare(a.Major, b.Major); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Minor, b.Minor); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Patch, b.Patch); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Revision, b.Revision); c != 0 {
		return c
	}
	// Stable release is newer than a prerelease of the same version.
	if a.Prerelease == "" && b.Prerelease != "" {
		return 1
	}
	if a.Prerelease != "" && b.Prerelease == "" {
		return -1
	}
	return comparePrerelease(a.Prerelease, b.Prerelease)
}

// comparePrerelease implements SemVer 2.0.0 §11.4 dot-separated identifier comparison
// so numeric segments compare numerically (e.g. rc.10 > rc.2).
func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < min(len(pa), len(pb)); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := parseStrictUint(pa[i])
		nb, errB := parseStrictUint(pb[i])
		if errA == nil && errB == nil {
			if c := cmp.Compare(na, nb); c != 0 {
				return c
			}
			continue
		}
		// Numeric identifiers have lower precedence than non-numeric identifiers.
		if errA == nil && errB != nil {
			return -1
		}
		if errA != nil && errB == nil {
			return 1
		}
		return strings.Compare(pa[i], pb[i])
	}
	return cmp.Compare(len(pa), len(pb))
}

// ClassifyBump categorizes an upgrade from current to latest.
// Downgrades, equal versions, and unparseable strings return BumpUnknown.
func ClassifyBump(current, latest string) core.BumpType {
	if strings.TrimSpace(current) == strings.TrimSpace(latest) {
		return core.BumpUnknown
	}
	cur, okCur := Parse(current)
	lat, okLat := Parse(latest)
	if !okCur || !okLat || Compare(lat, cur) <= 0 {
		return core.BumpUnknown
	}

	if lat.Major > cur.Major {
		return core.BumpMajor
	}
	if lat.Minor > cur.Minor {
		return core.BumpMinor
	}
	return core.BumpPatch
}
