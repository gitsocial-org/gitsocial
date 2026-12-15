// mapping_test.go - Tests for mapping file logic
package importpkg

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

func TestMappingKey(t *testing.T) {
	cases := []struct {
		platform, itemType, id, want string
	}{
		{"github", "issue", "42", "github:issue:42"},
		{"gitlab", "pr", "100", "gitlab:pr:100"},
		{"github", "milestone", "v1.0", "github:milestone:v1.0"},
	}
	for _, c := range cases {
		got := MappingKey(c.platform, c.itemType, c.id)
		if got != c.want {
			t.Errorf("MappingKey(%q, %q, %q) = %q, want %q", c.platform, c.itemType, c.id, got, c.want)
		}
	}
}

func TestMappingFile_IsMapped(t *testing.T) {
	m := &MappingFile{Items: map[string]MappedItem{
		"github:issue:1": {Hash: "abc123", Branch: "gitmsg/pm", Type: "issue"},
	}}
	if !m.IsMapped("github:issue:1") {
		t.Error("IsMapped should return true for existing key")
	}
	if m.IsMapped("github:issue:2") {
		t.Error("IsMapped should return false for missing key")
	}
}

func TestMappingFile_Record(t *testing.T) {
	m := &MappingFile{Items: make(map[string]MappedItem)}
	m.Record("github:issue:1", MappedItem{Hash: "abc123", Branch: "gitmsg/pm", Type: "issue"})
	if !m.IsMapped("github:issue:1") {
		t.Error("Record did not add item")
	}
	item := m.Items["github:issue:1"]
	if item.Hash != "abc123" || item.Branch != "gitmsg/pm" || item.Type != "issue" {
		t.Errorf("Record stored %+v", item)
	}
}

func TestMappingFile_GetHash(t *testing.T) {
	m := &MappingFile{Items: map[string]MappedItem{
		"github:issue:1": {Hash: "abc123"},
	}}
	if got := m.GetHash("github:issue:1"); got != "abc123" {
		t.Errorf("GetHash(existing) = %q, want abc123", got)
	}
	if got := m.GetHash("github:issue:99"); got != "" {
		t.Errorf("GetHash(missing) = %q, want empty", got)
	}
}

func TestReadWriteMapping(t *testing.T) {
	dir := t.TempDir()
	repoURL := "https://github.com/test/repo"
	m, err := readMappingFile(dir, protocol.RepoID(repoURL), "")
	if err != nil {
		t.Fatalf("ReadMapping: %v", err)
	}
	if m == nil || m.Items == nil {
		t.Fatal("ReadMapping returned nil or nil Items for nonexistent file")
	}
	m.Source = "github"
	m.RepoURL = protocol.RepoID(repoURL)
	m.Record("github:issue:1", MappedItem{Hash: "abc123", Branch: "gitmsg/pm", Type: "issue"})
	if err := WriteMapping(gitmsg.Workspace{Now: time.Now()}, dir, protocol.RepoID(repoURL), "", m); err != nil {
		t.Fatalf("WriteMapping: %v", err)
	}
	loaded, err := readMappingFile(dir, protocol.RepoID(repoURL), "")
	if err != nil {
		t.Fatalf("ReadMapping after write: %v", err)
	}
	if !loaded.IsMapped("github:issue:1") {
		t.Error("written mapping not found after reload")
	}
	if loaded.Source != "github" || loaded.RepoURL != protocol.RepoID(repoURL) {
		t.Errorf("metadata mismatch: source=%q, repo=%q", loaded.Source, loaded.RepoURL)
	}
	if loaded.Version != mappingSchemaVersion {
		t.Errorf("Version = %d, want %d", loaded.Version, mappingSchemaVersion)
	}
}

func TestReadMapping_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "imports", "test.json")
	os.MkdirAll(filepath.Dir(path), 0755)
	os.WriteFile(path, []byte("not json"), 0644)
	if _, err := readMappingFile(dir, "", path); err == nil {
		t.Fatal("ReadMapping should fail for invalid JSON (a silent empty would re-import everything)")
	}
}

func TestReadMapping_NewerSchema(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "imports", "test.json")
	os.MkdirAll(filepath.Dir(path), 0755)
	os.WriteFile(path, []byte(`{"version": 999, "items": {}}`), 0644)
	if _, err := readMappingFile(dir, "", path); err == nil {
		t.Fatal("ReadMapping should reject a mapping written by a newer schema")
	}
}

func TestLockMapping(t *testing.T) {
	dir := t.TempDir()
	repoURL := "https://github.com/test/repo"
	unlock, err := LockMapping(dir, protocol.RepoID(repoURL), "")
	if err != nil {
		t.Fatalf("LockMapping: %v", err)
	}
	if _, err := LockMapping(dir, protocol.RepoID(repoURL), ""); err == nil {
		t.Fatal("second LockMapping should fail while lock is held")
	}
	unlock()
	unlock2, err := LockMapping(dir, protocol.RepoID(repoURL), "")
	if err != nil {
		t.Fatalf("LockMapping after unlock: %v", err)
	}
	unlock2()
}

func TestResolveMappingPath_AbsoluteMapFile(t *testing.T) {
	got := ResolveMappingPath("/cache", "https://example.com/repo", "/tmp/custom.json")
	if got != "/tmp/custom.json" {
		t.Errorf("ResolveMappingPath(abs) = %q, want /tmp/custom.json", got)
	}
}

func TestResolveMappingPath_Default(t *testing.T) {
	got := ResolveMappingPath("/cache", "https://github.com/user/repo", "")
	want := filepath.Join("/cache", "imports", "github.com-user-repo.json")
	if got != want {
		t.Errorf("ResolveMappingPath(default) = %q, want %q", got, want)
	}
}

func TestReverseMapOriginURL(t *testing.T) {
	const github, gitlab = "https://github.com/user/repo", "https://gitlab.com/user/repo"
	cases := []struct {
		url      string
		wantType string
		wantID   string
	}{
		{"https://github.com/user/repo/issues/42", "issue", "42"},
		{"https://github.com/user/repo/issues/42#issuecomment-123456", "issue-comment", "123456"},
		{"https://github.com/user/repo/pull/7", "pr", "7"},
		{"https://github.com/user/repo/pull/7#issuecomment-987", "pr-comment", "987"},
		{"https://github.com/user/repo/discussions/5", "post", "5"},
		{"https://github.com/user/repo/discussions/5#discussioncomment-5-20240101T120000", "comment", "5-20240101T120000"},
		{"https://github.com/user/repo/milestone/3", "milestone", "3"},
		{"https://github.com/user/repo/releases/tag/v1.0.0", "release", "v1.0.0"},
		{"https://gitlab.com/user/repo/-/issues/9", "issue", "9"},
		{"https://gitlab.com/user/repo/-/issues/9#note_555", "issue-comment", "555"},
		{"https://gitlab.com/user/repo/-/merge_requests/4", "pr", "4"},
		{"https://gitlab.com/user/repo/-/merge_requests/4#note_777", "pr-comment", "777"},
		{"https://github.com/user/repo", "", ""},
		{"not-a-url", "", ""},
	}
	for _, c := range cases {
		repo := protocol.RepoID(github)
		if strings.Contains(c.url, "gitlab") {
			repo = gitlab
		}
		gotType, gotID := reverseMapOriginURL(c.url, repo)
		if gotType != c.wantType || gotID != c.wantID {
			t.Errorf("reverseMapOriginURL(%q) = (%q, %q), want (%q, %q)", c.url, gotType, gotID, c.wantType, c.wantID)
		}
	}
}

// TestParseRefComponents_refKey checks that a reference of the import is read by resolve.RefKey, a hint that ParseRef refuses included, with the default branch for a reference with no hint.
func TestParseRefComponents_refKey(t *testing.T) {
	const repo, fork = "https://example.com/team/repo", "https://example.com/team/fork"
	for ref, want := range map[string]string{
		"#commit:aaaa00000001@feature+x": repo + " aaaa00000001 feature+x",
		fork + "#commit:aaaa00000001":    fork + " aaaa00000001 gitmsg/pm",
		"#commit:aaaa00000001@gitmsg/pm": repo + " aaaa00000001 gitmsg/pm",
	} {
		key := parseRefComponents(ref, repo, "gitmsg/pm")
		if got := string(key.RepoURL) + " " + key.Hash + " " + key.Branch; got != want {
			t.Errorf("parseRefComponents(%q) = %q, want %q", ref, got, want)
		}
	}
}

// TestWriteMapping_stampsTheTimeOfTheValue: the import time of the mapping file is ws.Now.
func TestWriteMapping_stampsTheTimeOfTheValue(t *testing.T) {
	dir := t.TempDir()
	const repoURL = "https://github.com/test/stamp"
	m, err := readMappingFile(dir, repoURL, "")
	if err != nil {
		t.Fatalf("ReadMapping: %v", err)
	}
	ws := gitmsg.Workspace{Now: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}
	if err := WriteMapping(ws, dir, repoURL, "", m); err != nil {
		t.Fatalf("WriteMapping: %v", err)
	}
	loaded, err := readMappingFile(dir, repoURL, "")
	if err != nil || !loaded.ImportedAt.Equal(ws.Now) {
		t.Errorf("ImportedAt = %v, %v, want %v", loaded.ImportedAt, err, ws.Now)
	}
}

// TestRebuildMapping_onlyTheRepositoryOfTheImport keys only a commit whose origin URL is in the repository of the import, and reads a repository path of more than two parts, such as a GitLab subgroup.
func TestRebuildMapping_onlyTheRepositoryOfTheImport(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@forge.example"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatal(err)
		}
	}
	message := func(url string) string {
		return "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; origin-platform=\"gitlab\"; origin-url=\"" + url + "\"; v=\"0.1.0\""
	}
	messages := []string{message("https://forge.example/team/one/-/issues/5"), message("https://forge.example/group/sub/repo/-/issues/7")}
	if _, err := git.FastImportCommits(dir, "gitmsg/pm", messages, []time.Time{time.Unix(1700000000, 0), time.Unix(1700000001, 0)}); err != nil {
		t.Fatal(err)
	}
	ws := gitmsg.Workspace{Dir: dir}
	for _, c := range []struct {
		repo protocol.RepoID
		want []string
	}{
		{"https://forge.example/team/two", nil},
		{"https://forge.example/team/one", []string{"gitlab:issue:5"}},
		{"https://forge.example/group/sub/repo", []string{"gitlab:issue:7"}},
	} {
		mapping := &MappingFile{RepoURL: c.repo, Items: map[string]MappedItem{}}
		RebuildMapping(ws, mapping)
		var got []string
		for key := range mapping.Items {
			got = append(got, key)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("RebuildMapping for %s = %v, want %v", c.repo, got, c.want)
		}
	}
}

// TestRebuildMapping_sameRepositoryUnderEachScheme keys the items of one repository under each scheme, with user information and with an upper-case owner, for each form of the address of the run; a renamed repository is another repository (a known limit).
func TestRebuildMapping_sameRepositoryUnderEachScheme(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@forge.example"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatal(err)
		}
	}
	message := func(url string) string {
		return "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; origin-platform=\"github\"; origin-url=\"" + url + "\"; v=\"0.1.0\""
	}
	origins := []string{
		"https://forge.example/acme/widgets/issues/1",
		"http://forge.example/acme/widgets/issues/2",
		"ssh://git@forge.example/acme/widgets/issues/3",
		"https://forge.example/ACME/widgets/issues/4",
		"https://forge.example/acme/old-name/issues/5",
	}
	messages, times := make([]string, len(origins)), make([]time.Time, len(origins))
	for i, origin := range origins {
		messages[i], times[i] = message(origin), time.Unix(1700000000+int64(i), 0)
	}
	if _, err := git.FastImportCommits(dir, "gitmsg/pm", messages, times); err != nil {
		t.Fatal(err)
	}
	want := "github:issue:1,github:issue:2,github:issue:3,github:issue:4"
	for _, address := range []string{"https://forge.example/acme/widgets", "http://forge.example/acme/widgets", "ssh://git@forge.example/acme/widgets", "git@forge.example:acme/widgets.git"} {
		mapping := &MappingFile{RepoURL: protocol.NormalizeURL(address), Items: map[string]MappedItem{}}
		RebuildMapping(gitmsg.Workspace{Dir: dir}, mapping)
		got := make([]string, 0, len(mapping.Items))
		for key := range mapping.Items {
			got = append(got, key)
		}
		sort.Strings(got)
		if strings.Join(got, ",") != want {
			t.Errorf("RebuildMapping for %s = %v, want %s", address, got, want)
		}
	}
}

// TestReadMapping_repositoryOfTheCall: a mapping file with another or no repository names the repository of the call after the read.
func TestReadMapping_repositoryOfTheCall(t *testing.T) {
	dir := t.TempDir()
	const repo = protocol.RepoID("https://forge.example/acme/widgets")
	m := &MappingFile{Items: map[string]MappedItem{}}
	if err := WriteMapping(gitmsg.Workspace{Now: time.Now()}, dir, repo, "", m); err != nil {
		t.Fatal(err)
	}
	loaded, err := readMappingFile(dir, repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.RepoURL != repo {
		t.Errorf("RepoURL = %q, want %q", loaded.RepoURL, repo)
	}
}
