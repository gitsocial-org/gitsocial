// release.go - The type of an item, the version of a release, the latest release, the download link of an asset and the order of tags (GITRELEASE.md)
package resolve

import (
	"slices"
	"strconv"
	"strings"
)

// ReleaseVersion is a release as the rule of the latest reads it: its version field, its prerelease mark, whether it is retracted, its time and its hash.
type ReleaseVersion struct {
	Version    string `json:"version"`
	Prerelease bool   `json:"prerelease"`
	Retracted  bool   `json:"retracted"`
	Time       int64  `json:"time"`
	Hash       string `json:"hash"`
}

// maxSafeVersion is the largest version number that Go and JavaScript both read with no loss.
const maxSafeVersion = 1<<53 - 1

// ItemType returns the type of an item of an extension: its type field, else the default type of the extension.
func ItemType(ext, typ string) string {
	if typ != "" {
		return typ
	}
	return DefaultType(ext)
}

// VersionOf returns the version of a release: its version field, else its tag when that gives a text that starts with a digit, each with its outer spaces and one lower-case v before a digit removed; "" for none.
func VersionOf(tag, version string) string {
	if v := withoutV(strings.TrimSpace(version)); v != "" {
		return v
	}
	if v := withoutV(strings.TrimSpace(tag)); startsWithDigit(v) {
		return v
	}
	return ""
}

// VersionLabel returns a version as a display shows it: v and the version when it starts with a digit, else the text as it is.
func VersionLabel(version string) string {
	if startsWithDigit(version) {
		return "v" + version
	}
	return version
}

// withoutV removes one lower-case v before a digit from the start of a text.
func withoutV(s string) string {
	if s != "" && s[0] == 'v' && startsWithDigit(s[1:]) {
		return s[1:]
	}
	return s
}

// startsWithDigit reports whether a text starts with an ASCII digit.
func startsWithDigit(s string) bool {
	return s != "" && s[0] >= '0' && s[0] <= '9'
}

// stableVersion returns the numbers of a version major.minor.patch with no prerelease suffix, the build metadata after + cut; ok is false for any other text, a leading v and a leading zero included.
func stableVersion(version string) ([3]int64, bool) {
	var parts [3]int64
	version, _, _ = strings.Cut(version, "+")
	fields := strings.Split(version, ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, f := range fields {
		if f == "" || strings.Trim(f, "0123456789") != "" || (len(f) > 1 && f[0] == '0') {
			return parts, false
		}
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil || n > maxSafeVersion {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// LatestRelease returns the index of the latest release, -1 for none: the release with the highest stable version that is not retracted and has no prerelease mark, the later version (LaterVersion) between equal versions; with no stable version, the latest release with no version that is neither retracted nor a prerelease.
func LatestRelease(releases []ReleaseVersion) int {
	best := -1
	var bestParts [3]int64
	for i, r := range releases {
		parts, ok := stableVersion(r.Version)
		if r.Retracted || r.Prerelease || !ok {
			continue
		}
		d := slices.Compare(parts[:], bestParts[:])
		if best < 0 || d > 0 || (d == 0 && LaterVersion(r.Time, r.Hash, releases[best].Time, releases[best].Hash)) {
			best, bestParts = i, parts
		}
	}
	if best >= 0 {
		return best
	}
	for i, r := range releases {
		if r.Retracted || r.Prerelease || r.Version != "" {
			continue
		}
		if best < 0 || LaterVersion(r.Time, r.Hash, releases[best].Time, releases[best].Hash) {
			best = i
		}
	}
	return best
}

// AssetURL returns the download link of a release asset (GITRELEASE.md 3.2): the artifact-url with no trailing slash, a slash and the file name; "" when the artifact-url is empty or the link does not start with http:// or https://, in any case, or with a slash that no second slash or backslash follows.
func AssetURL(base, name string) string {
	base = strings.TrimRight(base, "/")
	if base == "" {
		return ""
	}
	href := base + "/" + name
	lower := strings.ToLower(href)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || (strings.HasPrefix(href, "/") && !strings.ContainsAny(href[1:2], `/\`)) {
		return href
	}
	return ""
}

// TagBase returns a tag name without its hash suffix: a dot, a plus or a minus and 7 to 40 lower-case hex characters at its end.
func TagBase(name string) string {
	i := strings.LastIndexAny(name, ".+-")
	if rest := name[i+1:]; i >= 0 && len(rest) >= 7 && len(rest) <= 40 && strings.Trim(rest, "0123456789abcdef") == "" {
		return name[:i]
	}
	return name
}

// tagVersion returns the dotted version that a tag name without its hash suffix starts with, after an optional v, as numbers, and the text after it; ok is false when the name starts with no digit.
func tagVersion(name string) (key []float64, suffix string, ok bool) {
	base := TagBase(name)
	s := withoutV(base)
	isDigit := func(i int) bool { return i < len(s) && s[i] >= '0' && s[i] <= '9' }
	if !isDigit(0) {
		return nil, base, false
	}
	end := 0
	for {
		start := end
		for isDigit(end) {
			end++
		}
		n, _ := strconv.ParseFloat(s[start:end], 64) // only digits, so the parse does not fail
		key = append(key, n)
		if end >= len(s) || s[end] != '.' || !isDigit(end+1) {
			return key, s[end:], true
		}
		end++
	}
}

// CompareTags orders two tag names for the tag list: -1 when a comes first; the higher dotted version first, a missing part read as 0, a plain version before one with a suffix, two suffixes by name; a name with a version before a name with none, and those by name from the highest; names compare by bytes.
func CompareTags(a, b string) int {
	va, sa, oka := tagVersion(a)
	vb, sb, okb := tagVersion(b)
	switch {
	case oka && okb:
		for i := 0; i < max(len(va), len(vb)); i++ {
			if d := versionPart(vb, i) - versionPart(va, i); d != 0 {
				if d < 0 {
					return -1
				}
				return 1
			}
		}
		if (sa == "") != (sb == "") {
			if sa == "" {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	case oka:
		return -1
	case okb:
		return 1
	}
	return strings.Compare(b, a)
}

// versionPart returns one part of a tag version, 0 past its end.
func versionPart(v []float64, i int) float64 {
	if i < len(v) {
		return v[i]
	}
	return 0
}

// TagOrder returns the indexes of the tags in the order of the tag list: by CompareTags, and the tags of one TagBase newest first by time in the places of their group, equal times in the order of CompareTags.
func TagOrder(names []string, times []int64) []int {
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return CompareTags(names[a], names[b]) })
	groups := map[string][]int{}
	var keys []string
	for slot, i := range order {
		key := TagBase(names[i])
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], slot)
	}
	out := slices.Clone(order)
	for _, key := range keys {
		slots := groups[key]
		if len(slots) < 2 {
			continue
		}
		members := make([]int, len(slots))
		for j, slot := range slots {
			members[j] = order[slot]
		}
		slices.SortStableFunc(members, func(a, b int) int {
			switch {
			case times[a] > times[b]:
				return -1
			case times[a] < times[b]:
				return 1
			}
			return 0
		})
		for j, slot := range slots {
			out[slot] = members[j]
		}
	}
	return out
}
