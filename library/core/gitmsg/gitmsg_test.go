// gitmsg_test.go - Tests for gitmsg protocol-level storage
package gitmsg

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var baseRepoDir string

func TestMain(m *testing.M) {
	dir, err := testutil.NewRepoTemplate()
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	baseRepoDir = dir
	os.Exit(m.Run())
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	return testutil.CopyRepo(t, baseRepoDir)
}

func setupTestDB(t *testing.T) {
	t.Helper()
	testutil.OpenTempCache(t, "")
}

// --- Config tests ---

func TestWriteExtConfig_ReadExtConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	config := map[string]interface{}{
		"branch": "gitmsg/social",
		"key1":   "value1",
	}
	err := WriteExtConfig(dir, "social", config)
	if err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}

	result, err := ReadExtConfig(dir, "social")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if result == nil {
		t.Fatal("ReadExtConfig() returned nil")
	}
	if result["branch"] != "gitmsg/social" {
		t.Errorf("branch = %q, want gitmsg/social", result["branch"])
	}
	if result["key1"] != "value1" {
		t.Errorf("key1 = %q, want value1", result["key1"])
	}
}

func TestWriteExtConfig_addsVersion(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	config := map[string]interface{}{"branch": "gitmsg/social"}
	WriteExtConfig(dir, "social", config)

	result, _ := ReadExtConfig(dir, "social")
	if result["version"] == nil {
		t.Error("version should be auto-added")
	}
}

func TestWriteExtConfig_existingVersion(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	config := map[string]interface{}{
		"version": "1.0.0",
		"branch":  "gitmsg/social",
	}
	WriteExtConfig(dir, "social", config)

	result, _ := ReadExtConfig(dir, "social")
	if result["version"] != "1.0.0" {
		t.Errorf("version = %v, want 1.0.0 (should not override)", result["version"])
	}
}

func TestWriteExtConfig_identicalContentSkipsCommit(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	config := map[string]interface{}{"branch": "gitmsg/social"}
	if err := WriteExtConfig(dir, "social", config); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	first, err := git.ReadRef(dir, "refs/gitmsg/social/config")
	if err != nil {
		t.Fatalf("ReadRef() error = %v", err)
	}

	// Rewriting identical content must not move the ref (no new commit).
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/social"}); err != nil {
		t.Fatalf("WriteExtConfig() rewrite error = %v", err)
	}
	second, err := git.ReadRef(dir, "refs/gitmsg/social/config")
	if err != nil {
		t.Fatalf("ReadRef() error = %v", err)
	}
	if second != first {
		t.Errorf("identical rewrite moved the config ref: %s -> %s", first, second)
	}

	// A real change still commits.
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/other"}); err != nil {
		t.Fatalf("WriteExtConfig() change error = %v", err)
	}
	third, err := git.ReadRef(dir, "refs/gitmsg/social/config")
	if err != nil {
		t.Fatalf("ReadRef() error = %v", err)
	}
	if third == first {
		t.Error("changed content did not move the config ref")
	}
	parent, err := git.ExecGit(dir, []string{"rev-parse", "--short=12", third + "^"})
	if err != nil {
		t.Fatalf("rev-parse %s^ error = %v", third, err)
	}
	if got := strings.TrimSpace(parent.Stdout); got != first {
		t.Errorf("the changed config commit parents on %s, want the config commit it replaces, %s", got, first)
	}

	// The same content again, now over a config commit that has a parent.
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/other"}); err != nil {
		t.Fatalf("WriteExtConfig() second rewrite error = %v", err)
	}
	fourth, err := git.ReadRef(dir, "refs/gitmsg/social/config")
	if err != nil {
		t.Fatalf("ReadRef() error = %v", err)
	}
	if fourth != third {
		t.Errorf("identical rewrite over a parented config moved the ref: %s -> %s", third, fourth)
	}
}

// TestReadExtConfig_secondReadHitsTheMemo asserts the second read is served by the memo, not by the ref behind it.
func TestReadExtConfig_secondReadHitsTheMemo(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/first"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	first, err := ReadExtConfig(dir, "social")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if first["branch"] != "gitmsg/first" {
		t.Fatalf("branch = %v, want gitmsg/first", first["branch"])
	}

	// Move the ref without invalidating, so only an uncached read could see it.
	hash, err := git.CreateCommitTree(dir, `{"branch": "gitmsg/second"}`, "")
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	if err := git.WriteRef(dir, "refs/gitmsg/social/config", hash); err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}

	second, err := ReadExtConfig(dir, "social")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if second["branch"] != "gitmsg/first" {
		t.Errorf("branch = %v on the second read, want gitmsg/first from the memo", second["branch"])
	}

	InvalidateExtConfig(dir, "social")
	third, err := ReadExtConfig(dir, "social")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if third["branch"] != "gitmsg/second" {
		t.Errorf("branch = %v after InvalidateExtConfig, want gitmsg/second", third["branch"])
	}
}

// TestReadExtConfig_missingRefIsNoConfig: a missing config ref gives no config and no error.
func TestReadExtConfig_missingRefIsNoConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	config, err := ReadExtConfig(dir, "nonexistent")
	if err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if config != nil {
		t.Errorf("ReadExtConfig() = %v, want nil", config)
	}
}

func TestGetExtConfigValue_string(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"branch": "gitmsg/social",
		"key":    "value",
	})

	val, ok := GetExtConfigValue(dir, "social", "key")
	if !ok {
		t.Error("ok should be true")
	}
	if val != "value" {
		t.Errorf("val = %q, want value", val)
	}
}

func TestGetExtConfigValue_float(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"count": 42.0,
	})

	val, ok := GetExtConfigValue(dir, "social", "count")
	if !ok {
		t.Error("ok should be true")
	}
	if val != "42" {
		t.Errorf("val = %q, want 42", val)
	}
}

func TestGetExtConfigValue_bool(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"enabled": true,
	})

	val, ok := GetExtConfigValue(dir, "social", "enabled")
	if !ok {
		t.Error("ok should be true")
	}
	if val != "true" {
		t.Errorf("val = %q, want true", val)
	}
}

func TestGetExtConfigValue_noConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	val, ok := GetExtConfigValue(dir, "nonexistent", "key")
	if ok {
		t.Error("ok should be false")
	}
	if val != "" {
		t.Errorf("val = %q, want empty", val)
	}
}

func TestGetExtConfigValue_missingKey(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/social"})

	val, ok := GetExtConfigValue(dir, "social", "nonexistent")
	if ok {
		t.Error("ok should be false for missing key")
	}
	if val != "" {
		t.Errorf("val = %q, want empty", val)
	}
}

func TestSetExtConfigValue(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	err := SetExtConfigValue(dir, "social", "branch", "gitmsg/social")
	if err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}

	val, ok := GetExtConfigValue(dir, "social", "branch")
	if !ok {
		t.Error("ok should be true")
	}
	if val != "gitmsg/social" {
		t.Errorf("val = %q, want gitmsg/social", val)
	}
}

// TestSetExtConfigValue_boolean checks that true and false are stored as JSON booleans and other text as a string.
func TestSetExtConfigValue_boolean(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, tt := range []struct {
		value string
		want  interface{}
	}{{"true", true}, {"false", false}, {"yes", "yes"}} {
		if err := SetExtConfigValue(dir, "review", "require-review", tt.value); err != nil {
			t.Fatalf("SetExtConfigValue(%q) error = %v", tt.value, err)
		}
		config, err := ReadExtConfig(dir, "review")
		if err != nil {
			t.Fatalf("ReadExtConfig() error = %v", err)
		}
		if got := config["require-review"]; got != tt.want {
			t.Errorf("after set %q, stored value = %#v, want %#v", tt.value, got, tt.want)
		}
		if got, ok := GetExtConfigValue(dir, "review", "require-review"); !ok || got != tt.value {
			t.Errorf("after set %q, GetExtConfigValue() = %q, %v, want %q, true", tt.value, got, ok, tt.value)
		}
	}
}

// TestSetExtConfigValue_refusesObject: a set of a key whose stored value is an object or a list is refused, the error names the command of the site keys, and the config is equal after.
func TestSetExtConfigValue_refusesObject(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	stored := map[string]interface{}{"site": map[string]interface{}{"title": "A title"}, "boards": []interface{}{"one"}}
	if err := WriteExtConfig(dir, "core", stored); err != nil {
		t.Fatal(err)
	}
	before, _ := git.ReadRef(dir, extConfigRef("core"))
	for _, tt := range []struct{ key, value, want string }{{"site", "x", "gitsocial config site set"}, {"site", "true", "gitsocial config site set"}, {"boards", "x", "boards"}} {
		if err := SetExtConfigValue(dir, "core", tt.key, tt.value); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("SetExtConfigValue(%s, %s) error = %v, want a refusal that names %q", tt.key, tt.value, err, tt.want)
		}
	}
	InvalidateExtConfig(dir, "core")
	config, _ := ReadExtConfig(dir, "core")
	site, isObject := config["site"].(map[string]interface{})
	boards, isList := config["boards"].([]interface{})
	if after, _ := git.ReadRef(dir, extConfigRef("core")); after != before || !isObject || !isList || fmt.Sprint(site) != "map[title:A title]" || fmt.Sprint(boards) != "[one]" {
		t.Errorf("config after the refused sets = %v, want it equal", config)
	}
}

// TestSetExtConfigValue_refusesObjectKeyWithNoValue: a key that holds an object or a list by its definition is refused for a text value also when no value is stored, and no config is written.
func TestSetExtConfigValue_refusesObjectKeyWithNoValue(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := WriteExtConfig(dir, "pm", map[string]interface{}{"framework": "kanban"}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ ext, key, value, want string }{
		{"core", "site", "x", "gitsocial config site set"},
		{"core", "site", "true", "gitsocial config site set"},
		{"pm", "boards", "x", "the board config has no command yet"},
	} {
		before, _ := git.ReadRef(dir, extConfigRef(tt.ext))
		if err := SetExtConfigValue(dir, tt.ext, tt.key, tt.value); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("SetExtConfigValue(%s, %s, %s) error = %v, want a refusal that says %q", tt.ext, tt.key, tt.value, err, tt.want)
		}
		if after, _ := git.ReadRef(dir, extConfigRef(tt.ext)); after != before {
			t.Errorf("SetExtConfigValue(%s, %s, %s) wrote the config", tt.ext, tt.key, tt.value)
		}
	}
}

func TestSetExtConfigValue_existing(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	SetExtConfigValue(dir, "social", "branch", "gitmsg/social")
	SetExtConfigValue(dir, "social", "branch", "gitmsg/social2")

	val, _ := GetExtConfigValue(dir, "social", "branch")
	if val != "gitmsg/social2" {
		t.Errorf("val = %q, want gitmsg/social2", val)
	}
}

func TestDeleteExtConfigKey(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"branch": "gitmsg/social",
		"extra":  "data",
	})

	err := DeleteExtConfigKey(dir, "social", "extra")
	if err != nil {
		t.Fatalf("DeleteExtConfigKey() error = %v", err)
	}

	_, ok := GetExtConfigValue(dir, "social", "extra")
	if ok {
		t.Error("key should be deleted")
	}
}

func TestDeleteExtConfigKey_noConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	err := DeleteExtConfigKey(dir, "nonexistent", "key")
	if err != nil {
		t.Errorf("DeleteExtConfigKey() should not error on missing config, got %v", err)
	}
}

func TestListExtConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"branch": "gitmsg/social",
		"key1":   "val1",
	})

	result := ListExtConfig(dir, "social")
	if len(result) < 2 {
		t.Fatalf("len(result) = %d, want >= 2", len(result))
	}

	found := false
	for _, kv := range result {
		if kv.Key == "key1" && kv.Value == "val1" {
			found = true
		}
	}
	if !found {
		t.Error("ListExtConfig should include key1=val1")
	}
}

func TestListExtConfig_noConfig(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	result := ListExtConfig(dir, "nonexistent")
	if result != nil {
		t.Errorf("ListExtConfig() = %v, want nil", result)
	}
}

func TestGetExtBranch_default(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	branch := GetExtBranch(dir, "social")
	if branch != "gitmsg/social" {
		t.Errorf("GetExtBranch() = %q, want gitmsg/social", branch)
	}
}

func TestGetExtBranch_configured(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	SetExtConfigValue(dir, "social", "branch", "custom-branch")

	branch := GetExtBranch(dir, "social")
	if branch != "custom-branch" {
		t.Errorf("GetExtBranch() = %q, want custom-branch", branch)
	}
}

func TestGetExtBranch_configuredIsIgnoredOutsideSocial(t *testing.T) {
	t.Parallel()

	for _, ext := range []string{"pm", "review", "release", "memo"} {
		dir := initTestRepo(t)
		SetExtConfigValue(dir, ext, "branch", "custom-branch")
		if branch := GetExtBranch(dir, ext); branch != "gitmsg/"+ext {
			t.Errorf("GetExtBranch(%q) = %q, want gitmsg/%s", ext, branch, ext)
		}
	}

	dir := initTestRepo(t)
	SetExtConfigValue(dir, "social", "branch", "custom-branch")
	if branch := GetExtBranch(dir, "social"); branch != "custom-branch" {
		t.Errorf("GetExtBranch(\"social\") = %q, want custom-branch", branch)
	}
}

// TestIsExtInitialized checks that the version key alone marks an extension initialized.
func TestIsExtInitialized(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	if IsExtInitialized(dir, "pm") {
		t.Error("should be false before init")
	}

	if err := WriteExtConfig(dir, "pm", map[string]interface{}{"framework": "kanban"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}

	if _, ok := GetExtConfigValue(dir, "pm", "branch"); ok {
		t.Error("the config carries a branch key")
	}
	if !IsExtInitialized(dir, "pm") {
		t.Error("should be true once the config carries a version")
	}
}

func TestGetExtBranches(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create gitmsg branches
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "social", Signing: git.Unsigned})
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/pm", Message: "pm", Signing: git.Unsigned})

	branches := GetExtBranches(dir)
	if len(branches) < 2 {
		t.Errorf("len(branches) = %d, want >= 2", len(branches))
	}
}

func TestGetExtBranches_none(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	branches := GetExtBranches(dir)
	if branches != nil {
		t.Errorf("GetExtBranches() = %v, want nil", branches)
	}
}

// --- List tests ---

func TestWriteList_ReadList(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	data := ListData{
		Version: "0.1.0",
		ID:      "test-list",
		Name:    "Test List",
	}
	if err := WriteList(dir, "social", "following", data); err != nil {
		t.Fatalf("WriteList() error = %v", err)
	}
	if err := AddListMember(dir, "social", "following", "https://github.com/user/repo"); err != nil {
		t.Fatalf("AddListMember() error = %v", err)
	}

	result, err := ReadList(dir, "social", "following")
	if err != nil {
		t.Fatalf("ReadList() error = %v", err)
	}
	if result == nil {
		t.Fatal("ReadList() returned nil")
	}
	if result.Name != "Test List" {
		t.Errorf("Name = %q, want Test List", result.Name)
	}
	if len(result.Repositories) != 1 {
		t.Errorf("len(Repositories) = %d, want 1", len(result.Repositories))
	}
}

func TestReadList_noRef(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	result, err := ReadList(dir, "social", "nonexistent")
	if err != nil {
		t.Fatalf("ReadList() error = %v", err)
	}
	if result != nil {
		t.Errorf("ReadList() = %v, want nil", result)
	}
}

func TestWriteList_update(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "list1", Name: "List 1"})
	AddListMember(dir, "social", "following", "repo1")

	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "list1", Name: "List 1 Updated"})
	AddListMember(dir, "social", "following", "repo2")

	result, _ := ReadList(dir, "social", "following")
	if result.Name != "List 1 Updated" {
		t.Errorf("Name = %q, want List 1 Updated", result.Name)
	}
	if len(result.Repositories) != 2 {
		t.Errorf("len(Repositories) = %d, want 2", len(result.Repositories))
	}
}

func TestEnumerateLists(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "1", Name: "Following"})
	WriteList(dir, "social", "muted", ListData{Version: "0.1.0", ID: "2", Name: "Muted"})

	names, err := EnumerateLists(dir, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	if len(names) != 2 {
		t.Errorf("len(names) = %d, want 2", len(names))
	}
}

func TestEnumerateLists_empty(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	names, err := EnumerateLists(dir, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	if len(names) != 0 {
		t.Errorf("len(names) = %d, want 0", len(names))
	}
}

func TestDeleteList(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "1", Name: "Following"})

	err := DeleteList(dir, "social", "following")
	if err != nil {
		t.Fatalf("DeleteList() error = %v", err)
	}

	result, _ := ReadList(dir, "social", "following")
	if result != nil {
		t.Error("ReadList() should return nil after delete")
	}
}

func TestFindListAdditionTime(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "list1", Name: "Following"})
	AddListMember(dir, "social", "following", "https://github.com/user/repo")

	ts, hash, found := FindListAdditionTime(dir, "social", "following", "https://github.com/user/repo")
	if !found {
		t.Error("should find the repo in list")
	}
	if ts.IsZero() {
		t.Error("timestamp should not be zero")
	}
	if hash == "" {
		t.Error("hash should not be empty")
	}
}

// TestFindListAdditionTime_memberTextNotNormalized: a member stored with another spelling of the repository and a branch is found by the identity.
func TestFindListAdditionTime_memberTextNotNormalized(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "list1", Name: "Following"})
	if err := AddListMember(dir, "social", "following", "https://GitHub.com/user/repo.git#branch:main"); err != nil {
		t.Fatalf("AddListMember: %v", err)
	}
	if _, hash, found := FindListAdditionTime(dir, "social", "following", "https://github.com/user/repo"); !found || hash == "" {
		t.Errorf("FindListAdditionTime of the identity = %q, %v, want the commit of the add", hash, found)
	}
}

func TestFindListAdditionTime_notFound(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteList(dir, "social", "following", ListData{
		Version:      "0.1.0",
		ID:           "list1",
		Name:         "Following",
		Repositories: []string{"https://github.com/user/repo"},
	})

	_, _, found := FindListAdditionTime(dir, "social", "following", "https://github.com/other/repo")
	if found {
		t.Error("should not find a non-existent repo")
	}
}

func TestFindListAdditionTime_noList(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	_, _, found := FindListAdditionTime(dir, "social", "nonexistent", "https://github.com/user/repo")
	if found {
		t.Error("should not find in nonexistent list")
	}
}

// --- Refs tests ---

func TestParseRefOutput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  int
	}{
		{"empty", "", 0},
		{"single", "refs/gitmsg/social/config abc123", 1},
		{"multi", "refs/gitmsg/social/config abc123\nrefs/gitmsg/social/lists/following def456", 2},
		{"with empty lines", "refs/gitmsg/config abc\n\nrefs/gitmsg/lists def", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseRefOutput(tt.input)
			if len(result) != tt.want {
				t.Errorf("len(result) = %d, want %d", len(result), tt.want)
			}
		})
	}
}

func TestParseRefOutput_values(t *testing.T) {
	t.Parallel()
	result := parseRefOutput("refs/gitmsg/config hashvalue")
	if result["refs/gitmsg/config"] != "hashvalue" {
		t.Errorf("ref value = %q, want hashvalue", result["refs/gitmsg/config"])
	}
}

func TestGetUnpushedCounts_noBranch(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	counts, err := GetUnpushedCounts(dir, "", "")
	if err != nil {
		t.Fatalf("GetUnpushedCounts() error = %v", err)
	}
	if counts.Posts != 0 {
		t.Errorf("Posts = %d, want 0 for empty branch", counts.Posts)
	}
}

func TestGetUnpushedCounts_noRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create the gitmsg branch so there are commits to count
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 1", Signing: git.Unsigned})

	counts, err := GetUnpushedCounts(dir, "gitmsg/social", "")
	if err != nil {
		t.Fatalf("GetUnpushedCounts() error = %v", err)
	}
	// No remote tracking, should count all local commits as unpushed
	if counts.Posts == 0 {
		t.Error("Posts should be > 0 when no remote tracking")
	}
}

// --- History tests ---

func TestFormatHistory_empty(t *testing.T) {
	t.Parallel()
	result := FormatHistory(nil)
	if result != "No versions found." {
		t.Errorf("FormatHistory(nil) = %q, want 'No versions found.'", result)
	}
}

func TestFormatHistory_single(t *testing.T) {
	t.Parallel()
	versions := []MessageVersion{
		{
			CommitHash: "aabbccdd1234",
			Branch:     "main",
			Timestamp:  time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
			Content:    "Hello world",
		},
	}

	result := FormatHistory(versions)
	if result == "" {
		t.Error("result should not be empty")
	}
	if result == "No versions found." {
		t.Error("should format single version")
	}
}

func TestFormatHistory_multiple(t *testing.T) {
	t.Parallel()
	versions := []MessageVersion{
		{
			CommitHash: "edit12345678",
			Branch:     "main",
			Timestamp:  time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC),
			Content:    "Edited content",
			EditOf:     "#commit:aabbccdd1234@main",
		},
		{
			CommitHash: "aabbccdd1234",
			Branch:     "main",
			Timestamp:  time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
			Content:    "Original content",
		},
	}

	result := FormatHistory(versions)
	if result == "" {
		t.Error("result should not be empty")
	}
}

func TestFormatHistory_retracted(t *testing.T) {
	t.Parallel()
	versions := []MessageVersion{
		{
			CommitHash:  "aabbccdd1234",
			Branch:      "main",
			Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
			Content:     "Deleted content",
			IsRetracted: true,
		},
	}

	result := FormatHistory(versions)
	if result == "" {
		t.Error("result should not be empty")
	}
}

func TestFormatHistory_longHash(t *testing.T) {
	t.Parallel()
	versions := []MessageVersion{
		{
			CommitHash: "aabbccdd1234567890",
			Branch:     "main",
			Timestamp:  time.Now(),
			Content:    "Content",
		},
	}

	result := FormatHistory(versions)
	if result == "" {
		t.Error("result should not be empty")
	}
}

func TestFormatHistory_threeVersions(t *testing.T) {
	t.Parallel()
	versions := []MessageVersion{
		{CommitHash: "cccccccccccc", Branch: "main", Timestamp: time.Now(), Content: "V3", EditOf: "ref"},
		{CommitHash: "bbbbbbbbbbbb", Branch: "main", Timestamp: time.Now().Add(-time.Hour), Content: "V2", EditOf: "ref"},
		{CommitHash: "aaaaaaaaaaaa", Branch: "main", Timestamp: time.Now().Add(-2 * time.Hour), Content: "V1"},
	}

	result := FormatHistory(versions)
	if result == "" {
		t.Error("result should not be empty")
	}
}

// TestFormatHistory_proposal checks that a row that the reader marks as a proposal has no number and its full reference, and that current is the newest version, with the numbers from 1.
func TestFormatHistory_proposal(t *testing.T) {
	t.Parallel()
	owner, fork := protocol.RepoID("https://example.invalid/owner/repo"), protocol.RepoID("https://example.invalid/fork/repo")
	at := func(h int) time.Time { return time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC) }
	versions := []MessageVersion{
		{CommitHash: "dddddddddddd", Branch: "gitmsg/pm", RepoURL: fork, IsProposal: true, Timestamp: at(4), Content: "P2", EditOf: string(owner) + "#commit:aaaaaaaaaaaa@gitmsg/pm"},
		{CommitHash: "cccccccccccc", Branch: "gitmsg/pm", RepoURL: owner, Timestamp: at(3), Content: "V2", EditOf: "#commit:aaaaaaaaaaaa@gitmsg/pm"},
		{CommitHash: "bbbbbbbbbbbb", Branch: "gitmsg/pm", RepoURL: fork, IsProposal: true, Timestamp: at(2), Content: "P1", EditOf: string(owner) + "#commit:aaaaaaaaaaaa@gitmsg/pm"},
		{CommitHash: "aaaaaaaaaaaa", Branch: "gitmsg/pm", RepoURL: owner, Timestamp: at(1), Content: "V1"},
	}
	for i, label := range resolve.HistoryLabels([]bool{true, false, true, false}, true) {
		versions[i].Number, versions[i].Label = label.Number, label.Label
	}
	result := FormatHistory(versions)
	for _, want := range []string{
		"Proposal - " + string(fork) + "#commit:dddddddddddd@gitmsg/pm - ",
		"Version 2 (current) - #commit:cccccccccccc@gitmsg/pm - ",
		"Proposal - " + string(fork) + "#commit:bbbbbbbbbbbb@gitmsg/pm - ",
		"Version 1 (original) - #commit:aaaaaaaaaaaa@gitmsg/pm - ",
	} {
		if !strings.Contains(result, want) {
			t.Errorf("FormatHistory has no line %q:\n%s", want, result)
		}
	}
	if strings.Contains(result, "Version 3") || strings.Contains(result, "Version 4") {
		t.Errorf("FormatHistory numbers a proposal:\n%s", result)
	}
}

// TestGetHistory_proposalWithNoFirstVersion checks that the reader marks a proposal by the repository of the item when the first version is not in the cache and the oldest row is a proposal.
func TestGetHistory_proposalWithNoFirstVersion(t *testing.T) {
	setupTestDB(t)
	rows := testutil.HistoryWithNoFirstVersion(t)
	owner, fork := rows[0].RepoURL, rows[1].RepoURL
	versions, err := GetHistory(protocol.CreateRef(protocol.RefTypeCommit, rows[0].Hash, owner, rows[0].Branch), owner)
	if err != nil || len(versions) != 3 {
		t.Fatalf("GetHistory() = %d rows, %v, want the two edits and the proposal", len(versions), err)
	}
	if marks := fmt.Sprint(versions[0].IsProposal, versions[1].IsProposal, versions[2].IsProposal); marks != "false false true" {
		t.Errorf("the proposal marks of the rows from the latest = %s, want false false true", marks)
	}
	result := FormatHistory(versions)
	for _, want := range []string{
		"Version 2 (current) - #commit:dddddddddddd@gitmsg/pm - ",
		"Version 1 (v1) - #commit:cccccccccccc@gitmsg/pm - ",
		"Proposal - " + string(fork) + "#commit:bbbbbbbbbbbb@gitmsg/pm - ",
	} {
		if !strings.Contains(result, want) {
			t.Errorf("FormatHistory has no line %q:\n%s", want, result)
		}
	}
}

func TestGetHistory_noRef(t *testing.T) {
	setupTestDB(t)

	result, err := GetHistory("", "https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	if result != nil {
		t.Errorf("GetHistory() = %v, want nil for empty ref", result)
	}
}

func TestGetHistory_withData(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	_ = dir

	// Insert a canonical commit
	cache.InsertCommits([]cache.Commit{
		{
			Hash:      "aabbccdd1234",
			RepoURL:   "https://github.com/user/repo",
			Branch:    "main",
			Message:   "Hello world\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"",
			Timestamp: time.Now().UTC(),
		},
	})

	result, err := GetHistory("https://github.com/user/repo#commit:aabbccdd1234@main", "https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	if len(result) == 0 {
		t.Error("should find at least 1 version")
	}
}

func TestGetHistory_withWorkspaceURL(t *testing.T) {
	setupTestDB(t)

	cache.InsertCommits([]cache.Commit{
		{
			Hash:      "aabbccdd1234",
			RepoURL:   "https://github.com/user/repo",
			Branch:    "main",
			Message:   "Post content",
			Timestamp: time.Now().UTC(),
		},
	})

	// Ref without repository, should use workspaceURL
	result, err := GetHistory("#commit:aabbccdd1234@main", "https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	if len(result) == 0 {
		t.Error("should find version using workspace URL")
	}
}

func TestGetHistory_noBranch(t *testing.T) {
	setupTestDB(t)

	for _, branch := range []string{"main", "gitmsg/social"} {
		cache.InsertCommits([]cache.Commit{
			{
				Hash:      "aabbccdd1234",
				RepoURL:   "https://github.com/user/repo",
				Branch:    branch,
				Message:   "Post content",
				Timestamp: time.Now().UTC(),
			},
		})
	}

	// A ref without a branch finds the commit by repository and hash; between two live rows, the first branch by name, not main.
	result, err := GetHistory("https://github.com/user/repo#commit:aabbccdd1234", "https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	if len(result) != 1 || result[0].Branch != "gitmsg/social" {
		t.Errorf("GetHistory() = %+v, want the commit on gitmsg/social", result)
	}
}

// --- PushWithProgress tests ---

func TestPush_noBranches(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	result, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}
	if result.Commits != 0 {
		t.Errorf("Commits = %d, want 0", result.Commits)
	}
	if result.Refs != 0 {
		t.Errorf("Refs = %d, want 0", result.Refs)
	}
}

func TestPush_noRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create a gitmsg branch but no remote
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post", Signing: git.Unsigned})

	_, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil)
	if err == nil {
		t.Error("PushWithProgress() should error when no remote configured")
	}
}

func TestPush_dryRun(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create a gitmsg branch with commits
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 1", Signing: git.Unsigned})
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 2", Signing: git.Unsigned})

	// Push the branch to remote first so ValidatePushPreconditions passes
	git.ExecGit(dir, []string{"push", "origin", "gitmsg/social"})

	// Add more commits locally
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 3", Signing: git.Unsigned})

	result, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress() dry run error = %v", err)
	}
	if result.Commits == 0 {
		t.Error("Commits should be > 0 in dry run")
	}
}

func TestPush_dryRunWithUnpushedRefs(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create gitmsg branch and push it
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 1", Signing: git.Unsigned})
	git.ExecGit(dir, []string{"push", "origin", "gitmsg/social"})

	// Fetch so we have origin/gitmsg/social
	git.ExecGit(dir, []string{"fetch", "origin"})

	// Create more local commits (unpushed)
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 2", Signing: git.Unsigned})
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 3", Signing: git.Unsigned})

	result, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress() dry run error = %v", err)
	}
	if result.Commits < 2 {
		t.Errorf("Commits = %d, want >= 2", result.Commits)
	}
}

func TestGetUnpushedCounts_withRemote(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create gitmsg branch, push, then add more commits
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 1", Signing: git.Unsigned})
	git.ExecGit(dir, []string{"push", "origin", "gitmsg/social"})
	git.ExecGit(dir, []string{"fetch", "origin"})

	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 2", Signing: git.Unsigned})

	counts, err := GetUnpushedCounts(dir, "gitmsg/social", "")
	if err != nil {
		t.Fatalf("GetUnpushedCounts() error = %v", err)
	}
	if counts.Posts != 1 {
		t.Errorf("Posts = %d, want 1", counts.Posts)
	}
}

func TestGetUnpushedCounts_withLocalRefs(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create gitmsg refs (config + list)
	head, _ := git.ReadRef(dir, "HEAD")
	fullResult, _ := git.ExecGit(dir, []string{"rev-parse", head})
	git.WriteRef(dir, "refs/gitmsg/social/config", fullResult.Stdout)
	git.WriteRef(dir, "refs/gitmsg/social/lists/following/_meta", fullResult.Stdout)

	counts, err := GetUnpushedCounts(dir, "", "")
	if err != nil {
		t.Fatalf("GetUnpushedCounts() error = %v", err)
	}
	if counts.Lists == 0 {
		t.Error("Lists should be > 0 for unpushed list refs")
	}
}

func TestPush_withRefs(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create gitmsg refs
	head, _ := git.ReadRef(dir, "HEAD")
	fullResult, _ := git.ExecGit(dir, []string{"rev-parse", head})
	git.WriteRef(dir, "refs/gitmsg/social/config", fullResult.Stdout)

	result, err := PushWithProgress(dir, true, nil, "", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}
	if result.Refs == 0 {
		t.Error("Refs should be > 0")
	}
}

func TestPush_actualPush(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test")
	}

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})

	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"remote", "add", "origin", bareDir})
	git.ExecGit(dir, []string{"push", "origin", "main"})

	// Create gitmsg branch, push initial, then add more
	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 1", Signing: git.Unsigned})
	git.ExecGit(dir, []string{"push", "origin", "gitmsg/social"})
	git.ExecGit(dir, []string{"fetch", "origin"})

	git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/social", Message: "post 2", Signing: git.Unsigned})

	// Create unpushed gitmsg refs
	head, _ := git.ReadRef(dir, "HEAD")
	fullResult, _ := git.ExecGit(dir, []string{"rev-parse", head})
	git.WriteRef(dir, "refs/gitmsg/social/config", fullResult.Stdout)

	// Actual push (not dry run)
	result, err := PushWithProgress(dir, false, nil, "", false, false, false, nil, nil)
	if err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}
	if result.Commits == 0 {
		t.Error("Commits should be > 0")
	}
	if result.Refs == 0 {
		t.Error("Refs should be > 0")
	}
}

func TestGetExtConfigValue_emptyString(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"empty": "",
	})

	val, ok := GetExtConfigValue(dir, "social", "empty")
	if ok {
		t.Error("ok should be false for empty string value")
	}
	if val != "" {
		t.Errorf("val = %q, want empty", val)
	}
}

func TestListExtConfig_withNonStringValues(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	WriteExtConfig(dir, "social", map[string]interface{}{
		"branch": "gitmsg/social",
	})

	result := ListExtConfig(dir, "social")
	if result == nil {
		t.Fatal("ListExtConfig() returned nil")
	}
	// version is auto-added as string, branch is string
	for _, kv := range result {
		if kv.Value == "" {
			t.Errorf("key %q has empty value", kv.Key)
		}
	}
}

func TestEnumerateLists_filterEmpty(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// Create a list and verify enumeration works
	WriteList(dir, "social", "test", ListData{Version: "0.1.0", ID: "1", Name: "Test"})

	names, err := EnumerateLists(dir, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	for _, n := range names {
		if n == "" {
			t.Error("should not have empty name")
		}
	}
}

func TestGetHistory_withEditChain(t *testing.T) {
	setupTestDB(t)

	now := time.Now().UTC()

	// Insert canonical commit
	cache.InsertCommits([]cache.Commit{
		{
			Hash:      "aabbccdd1234",
			RepoURL:   "https://github.com/user/repo",
			Branch:    "main",
			Message:   "Original\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"",
			Timestamp: now.Add(-time.Hour),
		},
	})
	// Insert edit commit
	cache.InsertCommits([]cache.Commit{
		{
			Hash:      "eeff00112233",
			RepoURL:   "https://github.com/user/repo",
			Branch:    "main",
			Message:   "Edited\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"https://github.com/user/repo#commit:aabbccdd1234@main\"; v=\"0.1.0\"",
			Timestamp: now,
		},
	})
	cache.InsertVersion(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: "https://github.com/user/repo", Hash: "eeff00112233"}, Branch: "main"}, protocol.ResolvedRef{RepoURL: "https://github.com/user/repo", Hash: "aabbccdd1234", Branch: "main"}, false)

	result, err := GetHistory("https://github.com/user/repo#commit:eeff00112233@main", "https://github.com/user/repo")
	if err != nil {
		t.Fatalf("GetHistory() error = %v", err)
	}
	if len(result) < 2 {
		t.Errorf("len(result) = %d, want >= 2 (canonical + edit)", len(result))
	}
}

// TestGetHistory_orderAndFixedFields: the versions follow the order of the rule for each order of arrival, and each has the type of the first version.
func TestGetHistory_orderAndFixedFields(t *testing.T) {
	const repo = "https://github.com/user/repo"
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	post := func(hash, header string, minutes int) cache.Commit {
		return cache.Commit{Hash: hash, RepoURL: repo, Branch: "main", Timestamp: at.Add(time.Duration(minutes) * time.Minute),
			Message: "Text " + hash + "\n\nGitMsg: ext=\"social\"; " + header + "; v=\"0.1.0\""}
	}
	const ref = `edits="#commit:aabbccdd1234@main"`
	commits := []cache.Commit{
		post("aabbccdd1234", `type="post"`, 0),
		post("ccdd44556677", `type="comment"; `+ref, 1),
		post("ffee00112233", `type="post"; `+ref, 1),
		post("111122223333", ref+`; retracted="true"`, 2),
	}
	want := []string{"111122223333", "ffee00112233", "ccdd44556677", "aabbccdd1234"}
	for _, reverse := range []bool{false, true} {
		setupTestDB(t)
		for i := range commits {
			c := commits[i]
			if reverse {
				c = commits[len(commits)-1-i]
			}
			if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
				t.Fatalf("insert %s: %v", c.Hash, err)
			}
		}
		if _, err := cache.ReconcileVersions(); err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		versions, err := GetHistory(repo+"#commit:aabbccdd1234@main", repo)
		if err != nil {
			t.Fatalf("GetHistory() error = %v", err)
		}
		got := make([]string, 0, len(versions))
		for _, v := range versions {
			got = append(got, v.CommitHash)
			if v.Type != "post" || v.Fields["type"] != "post" {
				t.Errorf("reverse=%v: version %s has type %q, field %q, want post", reverse, v.CommitHash, v.Type, v.Fields["type"])
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("reverse=%v: GetHistory order = %v, want %v", reverse, got, want)
		}
	}
}

// TestReadExtConfig_missingRefLogsNoWarning: a missing config ref is no config and logs no warning.
func TestReadExtConfig_missingRefLogsNoWarning(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(previous)
	if config, err := ReadExtConfig(initTestRepo(t), "social"); config != nil || err != nil {
		t.Errorf("ReadExtConfig(no ref) = %v, %v, want no config", config, err)
	}
	if logged.Len() != 0 {
		t.Errorf("log of ReadExtConfig(no ref) = %q, want no warning", logged.String())
	}
}

// TestReadExtConfig_refNameThatIsAlsoAPath: a file in the work tree with the path of the config ref does not hide the ref.
func TestReadExtConfig_refNameThatIsAlsoAPath(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := WriteExtConfig(dir, "social", map[string]interface{}{"branch": "gitmsg/social"}); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	path := filepath.Join(dir, "refs", "gitmsg", "social", "config")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	InvalidateExtConfig(dir, "social")
	if config, err := ReadExtConfig(dir, "social"); err != nil || config["branch"] != "gitmsg/social" {
		t.Errorf("ReadExtConfig() = %v, %v, want the config of the ref", config, err)
	}
}
