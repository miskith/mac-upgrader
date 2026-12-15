package semver

import (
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

	// Strip cask comma build suffixes like "1.2.3,4567" or "1.2.3:4567".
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
		if rev, err := strconv.Atoi(s[idx+1:]); err == nil {
			v.Revision = rev
		}
		s = s[:idx]
	}

	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return Version{}, false
	}

	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := parseLeadingInt(p)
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

func parseLeadingInt(s string) (int, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(s[:end])
}

// Compare returns -1 if a < b, 0 if a == b, and 1 if a > b.
func Compare(a, b Version) int {
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	if a.Revision != b.Revision {
		return cmpInt(a.Revision, b.Revision)
	}
	// Stable release is newer than a prerelease of the same version.
	if a.Prerelease == "" && b.Prerelease != "" {
		return 1
	}
	if a.Prerelease != "" && b.Prerelease == "" {
		return -1
	}
	return strings.Compare(a.Prerelease, b.Prerelease)
}

// ClassifyBump categorizes an upgrade from current to latest.
func ClassifyBump(current, latest string) core.BumpType {
	if strings.TrimSpace(current) == strings.TrimSpace(latest) {
		return core.BumpUnknown
	}
	cur, okCur := Parse(current)
	lat, okLat := Parse(latest)
	if !okCur || !okLat {
		return core.BumpUnknown
	}

	if lat.Major > cur.Major {
		return core.BumpMajor
	}
	if lat.Major == cur.Major && lat.Minor > cur.Minor {
		return core.BumpMinor
	}
	if lat.Major == cur.Major && lat.Minor == cur.Minor {
		if lat.Patch > cur.Patch || lat.Revision > cur.Revision || (cur.Prerelease != "" && lat.Prerelease != cur.Prerelease) {
			return core.BumpPatch
		}
	}
	return core.BumpUnknown
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
