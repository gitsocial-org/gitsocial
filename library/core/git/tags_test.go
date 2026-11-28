// tags_test.go - Tag listing, the display order and the commit count
package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestListTags reads a lightweight and an annotated tag with the author and date of each, in display order, and orders two tags of one version base newest first by the date of each.
func TestListTags(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if _, err := ExecGit(dir, []string{"tag", "v0.1.0"}); err != nil {
		t.Fatalf("tag: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0644)
	ExecGit(dir, []string{"add", "a.txt"})
	ExecGit(dir, []string{"commit", "-m", "second"})
	if _, err := ExecGit(dir, []string{"-c", "user.name=Tagger", "-c", "user.email=tagger@test.com", "tag", "-a", "v1.0.0", "-m", "release"}); err != nil {
		t.Fatalf("annotated tag: %v", err)
	}
	tags, err := ListTags(dir)
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}
	if len(tags) != 2 || tags[0].Name != "v1.0.0" || tags[1].Name != "v0.1.0" {
		t.Fatalf("tags = %+v, want v1.0.0 then v0.1.0", tags)
	}
	head, _ := execGitSimple(dir, []string{"rev-parse", "HEAD"})
	head = strings.TrimSpace(head)
	if tags[0].Commit != head || tags[0].Author != "Tagger" || tags[0].Email != "tagger@test.com" || tags[0].Time == 0 || tags[0].SHA == head {
		t.Errorf("annotated tag = %+v, want the tagger, the tag date and the peeled commit", tags[0])
	}
	if tags[1].Author != "Test User" || tags[1].Commit != tags[1].SHA {
		t.Errorf("lightweight tag = %+v, want the commit author and sha", tags[1])
	}
	if n, err := CountCommits(dir, tags[0].Commit, tags[1].Commit); err != nil || n != 1 {
		t.Errorf("CountCommits since v0.1.0 = %d, %v, want 1", n, err)
	}
	if n, err := CountCommits(dir, tags[1].Commit, ""); err != nil || n != 1 {
		t.Errorf("CountCommits of the history = %d, %v, want 1", n, err)
	}
	for _, c := range []struct{ tag, date string }{{"v2.0.0.aaaaaaa", "@1700000000 +0000"}, {"v2.0.0.bbbbbbb", "@1800000000 +0000"}} {
		ExecGit(dir, []string{"commit", "--allow-empty", "--date", c.date, "-m", c.tag})
		if _, err := ExecGit(dir, []string{"tag", c.tag}); err != nil {
			t.Fatalf("tag %s: %v", c.tag, err)
		}
	}
	if tags, _ = ListTags(dir); len(tags) != 4 || tags[0].Name != "v2.0.0.bbbbbbb" || tags[1].Name != "v2.0.0.aaaaaaa" {
		t.Errorf("tags = %+v, want the two tags of one version base newest first by date", tags)
	}
}

// TestParseTagRef rejects a tag on a tree and a short line.
func TestParseTagRef(t *testing.T) {
	t.Parallel()
	if _, ok := ParseTagRef("short"); ok {
		t.Error("a short line parsed")
	}
	line := "t\x00sha\x00tree\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	if _, ok := ParseTagRef(line); ok {
		t.Error("a tag on a tree parsed")
	}
}
