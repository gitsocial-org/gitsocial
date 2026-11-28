// tags.go - Tag listing, the display order of tags and the commit count between two commits
package git

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// Tag is one tag that points at a commit: its ref sha, the commit, and the date and author of the tag, else of the commit.
type Tag struct {
	Name   string
	SHA    string
	Commit string
	Author string
	Email  string
	Time   int64
}

// tagRefFields are the for-each-ref fields of a tag and of the commit under an annotated tag.
var tagRefFields = []string{"refname:strip=2", "objectname", "objecttype", "*objectname", "*objecttype",
	"taggername", "taggeremail", "taggerdate:unix", "authorname", "authoremail", "authordate:unix",
	"*authorname", "*authoremail", "*authordate:unix"}

// TagRefFormat is the for-each-ref format whose lines ParseTagRef reads.
var TagRefFormat = "%(" + strings.Join(tagRefFields, ")%00%(") + ")"

// ParseTagRef reads one line of TagRefFormat; false for a line that is not a tag on a commit.
func ParseTagRef(line string) (Tag, bool) {
	f := strings.Split(line, "\x00")
	if len(f) != len(tagRefFields) {
		return Tag{}, false
	}
	t := Tag{Name: f[0], SHA: f[1]}
	switch {
	case f[2] == "commit":
		t.Commit, t.Author, t.Email, t.Time = f[1], f[8], trimAngleEmail(f[9]), parseUnixTime(f[10])
	case f[2] == "tag" && f[4] == "commit" && f[7] != "":
		t.Commit, t.Author, t.Email, t.Time = f[3], f[5], trimAngleEmail(f[6]), parseUnixTime(f[7])
	case f[2] == "tag" && f[4] == "commit":
		t.Commit, t.Author, t.Email, t.Time = f[3], f[11], trimAngleEmail(f[12]), parseUnixTime(f[13])
	default:
		return Tag{}, false
	}
	return t, true
}

// ListTags returns the tags of a repository that point at commits, in display order.
func ListTags(workdir string) ([]Tag, error) {
	out, err := execGitSimple(workdir, []string{"for-each-ref", "--format=" + TagRefFormat, "refs/tags"})
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	var tags []Tag
	for _, line := range strings.Split(out, "\n") {
		if t, ok := ParseTagRef(line); ok {
			tags = append(tags, t)
		}
	}
	names, times := make([]string, len(tags)), make([]int64, len(tags))
	for i, t := range tags {
		names[i], times[i] = t.Name, t.Time
	}
	ordered := make([]Tag, len(tags))
	for i, j := range resolve.TagOrder(names, times) {
		ordered[i] = tags[j]
	}
	return ordered, nil
}

// CountCommits counts the commits reachable from commit and not from base; an empty base counts the history of commit.
func CountCommits(workdir, commit, base string) (int, error) {
	args := []string{"rev-list", "--count", commit}
	if base != "" {
		args = append(args, "^"+base)
	}
	out, err := execGitSimple(workdir, args)
	if err != nil {
		return 0, fmt.Errorf("count commits: %w", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("count commits: %w", err)
	}
	return n, nil
}

// trimAngleEmail strips the angle brackets for-each-ref puts around an email.
func trimAngleEmail(s string) string {
	return strings.TrimSuffix(strings.TrimPrefix(s, "<"), ">")
}

// parseUnixTime parses a unix time field, 0 when empty or malformed.
func parseUnixTime(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64) // a malformed date orders as the oldest
	return n
}
