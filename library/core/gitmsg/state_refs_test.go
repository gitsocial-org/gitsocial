// state_refs_test.go - Tests for the removal of list members, lists and forks as tombstones, and the fetch of state refs
package gitmsg

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

const (
	testMember = "https://example.com/alice/repo#branch:main"
	testFork   = "https://example.com/alice/fork"
)

// newSharedRemote returns a workspace and a second clone whose origin is the same bare file remote.
func newSharedRemote(t *testing.T) (work, other string) {
	t.Helper()
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare")
	work = initTestRepo(t)
	other = initTestRepo(t)
	mustGit(t, work, "remote", "add", "origin", bare)
	mustGit(t, other, "remote", "add", "origin", bare)
	return work, other
}

// pushState pushes the state refs of dir to origin.
func pushState(t *testing.T, dir string) {
	t.Helper()
	if _, err := PushWithProgress(dir, false, nil, "origin", false, false, false, nil, nil); err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}
}

// fetchState fetches the state refs of origin as the workspace fetch does.
func fetchState(t *testing.T, dir string) {
	t.Helper()
	if err := FetchStateRefs(dir, "origin"); err != nil {
		t.Fatalf("FetchStateRefs() error = %v", err)
	}
}

// commitStateRef points ref at a new state commit with message on top of parent, and returns the commit.
func commitStateRef(t *testing.T, dir, ref, message, parent string) string {
	t.Helper()
	hash, err := git.CreateCommitTree(dir, message, parent)
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	if err := git.WriteRef(dir, ref, hash); err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}
	return hash
}

// pushStateForced replaces the state refs of origin with those of dir.
func pushStateForced(t *testing.T, dir string) {
	t.Helper()
	mustGit(t, dir, "push", "--force", "origin", "refs/gitmsg/*:refs/gitmsg/*")
}

// divergedStateRef gives work a local commit and origin a different commit on top of a shared tip of ref, and returns both commits.
func divergedStateRef(t *testing.T, work, other, ref string) (local, remote string) {
	t.Helper()
	base := commitStateRef(t, other, ref, "base", "")
	pushStateForced(t, other)
	fetchState(t, work)
	remote = commitStateRef(t, other, ref, "remote", base)
	pushStateForced(t, other)
	local = commitStateRef(t, work, ref, "local", base)
	return local, remote
}

// parentMessage returns the message of the parent of the tip of ref.
func parentMessage(t *testing.T, dir, ref string) string {
	t.Helper()
	msg, err := git.GetCommitMessage(dir, ref+"^")
	if err != nil {
		t.Fatalf("read parent of %s: %v", ref, err)
	}
	return strings.TrimSpace(msg)
}

// writeTestList writes the metadata of the list "following" with one member.
func writeTestList(t *testing.T, dir string) {
	t.Helper()
	if err := WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "following", Name: "Following"}); err != nil {
		t.Fatalf("WriteList() error = %v", err)
	}
	if err := AddListMember(dir, "social", "following", testMember); err != nil {
		t.Fatalf("AddListMember() error = %v", err)
	}
}

// listMembers returns the members of the list "following", or nil when the list does not exist.
func listMembers(t *testing.T, dir string) []string {
	t.Helper()
	data, err := ReadList(dir, "social", "following")
	if err != nil {
		t.Fatalf("ReadList() error = %v", err)
	}
	if data == nil {
		return nil
	}
	return data.Repositories
}

func TestRemoveListMember_survivesPushAndFetch(t *testing.T) {
	t.Parallel()
	work, _ := newSharedRemote(t)
	writeTestList(t, work)
	pushState(t, work)

	if err := RemoveListMember(work, "social", "following", testMember); err != nil {
		t.Fatalf("RemoveListMember() error = %v", err)
	}
	pushState(t, work)
	fetchState(t, work)

	if members := listMembers(t, work); len(members) != 0 {
		t.Errorf("members after push and fetch = %v, want none", members)
	}
}

func TestRemoveListMember_reachesSecondClone(t *testing.T) {
	t.Parallel()
	work, other := newSharedRemote(t)
	writeTestList(t, work)
	pushState(t, work)
	fetchState(t, other)
	if members := listMembers(t, other); len(members) != 1 {
		t.Fatalf("members in the second clone = %v, want 1", members)
	}

	if err := RemoveListMember(work, "social", "following", testMember); err != nil {
		t.Fatalf("RemoveListMember() error = %v", err)
	}
	pushState(t, work)
	fetchState(t, other)

	if members := listMembers(t, other); len(members) != 0 {
		t.Errorf("members in the second clone after its fetch = %v, want none", members)
	}
}

func TestRemoveListMember_idempotent(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	writeTestList(t, dir)
	itemRef := itemRefPath("social", "following", testMember)

	if err := RemoveListMember(dir, "social", "following", testMember); err != nil {
		t.Fatalf("RemoveListMember() error = %v", err)
	}
	tip := localRef(t, dir, itemRef)
	if tip == "" {
		t.Fatal("the member ref is gone after a removal, want a tombstone")
	}
	if err := RemoveListMember(dir, "social", "following", testMember); err != nil {
		t.Fatalf("second RemoveListMember() error = %v", err)
	}
	if got := localRef(t, dir, itemRef); got != tip {
		t.Errorf("tip after a second removal = %s, want %s", got, tip)
	}

	const absent = "https://example.com/nobody/repo#branch:main"
	if err := RemoveListMember(dir, "social", "following", absent); err != nil {
		t.Fatalf("RemoveListMember() of an absent member error = %v", err)
	}
	if got := localRef(t, dir, itemRefPath("social", "following", absent)); got != "" {
		t.Errorf("the removal of an absent member wrote ref %s", got)
	}
}

func TestAddListMember_afterRemoval(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	writeTestList(t, dir)

	if err := RemoveListMember(dir, "social", "following", testMember); err != nil {
		t.Fatalf("RemoveListMember() error = %v", err)
	}
	if err := AddListMember(dir, "social", "following", testMember); err != nil {
		t.Fatalf("AddListMember() error = %v", err)
	}

	if members := listMembers(t, dir); len(members) != 1 || members[0] != testMember {
		t.Errorf("members after a second add = %v, want [%s]", members, testMember)
	}
}

func TestDeleteList_survivesPushAndFetch(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	work, _ := newSharedRemote(t)
	writeTestList(t, work)
	pushState(t, work)

	if err := DeleteList(work, "social", "following"); err != nil {
		t.Fatalf("DeleteList() error = %v", err)
	}
	pushState(t, work)
	fetchState(t, work)

	names, err := EnumerateLists(work, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	if len(names) != 0 {
		t.Errorf("EnumerateLists() = %v, want none", names)
	}
	if data, _ := ReadList(work, "social", "following"); data != nil {
		t.Errorf("ReadList() = %+v, want nil", data)
	}
	if tip, live := ReadStateRef(work, itemRefPath("social", "following", testMember)); tip == "" || live {
		t.Errorf("member ref tip = %q live = %v, want a tombstone", tip, live)
	}
	if logs.Len() != 0 {
		t.Errorf("warnings for a deleted list: %s", logs.String())
	}
}

func TestCreateList_afterDelete(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	writeTestList(t, dir)
	if err := DeleteList(dir, "social", "following"); err != nil {
		t.Fatalf("DeleteList() error = %v", err)
	}

	if err := WriteList(dir, "social", "following", ListData{Version: "0.1.0", ID: "following", Name: "Again"}); err != nil {
		t.Fatalf("WriteList() error = %v", err)
	}

	names, err := EnumerateLists(dir, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	if len(names) != 1 || names[0] != "following" {
		t.Errorf("EnumerateLists() = %v, want [following]", names)
	}
	data, _ := ReadList(dir, "social", "following")
	if data == nil || data.Name != "Again" || len(data.Repositories) != 0 {
		t.Errorf("ReadList() = %+v, want the new list with no members", data)
	}
}

func TestAddFork_afterRemoval(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AddFork(dir, testFork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if err := RemoveFork(dir, testFork); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	if err := AddFork(dir, testFork); err != nil {
		t.Fatalf("second AddFork() error = %v", err)
	}

	if forks := ReadWorkspace(dir).Forks; len(forks) != 1 || forks[0] != testFork {
		t.Errorf("ReadWorkspace().Forks = %v, want [%s]", forks, testFork)
	}
	if msg := parentMessage(t, dir, forkRefPath(testFork)); msg != "" {
		t.Errorf("parent of the second add = %q, want the tombstone", msg)
	}
}

func TestAddForks_keepsRemoval(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AddFork(dir, testFork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if err := RemoveFork(dir, testFork); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}

	added, err := AddForks(dir, []string{testFork})
	if err != nil {
		t.Fatalf("AddForks() error = %v", err)
	}
	if added != 0 {
		t.Errorf("AddForks() added = %d, want 0", added)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks = %v, want none", forks)
	}
}

func TestRemoveFork_survivesPushAndFetch(t *testing.T) {
	t.Parallel()
	work, _ := newSharedRemote(t)
	if err := AddFork(work, testFork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	pushState(t, work)

	if err := RemoveFork(work, testFork); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	pushState(t, work)
	fetchState(t, work)

	if forks := ReadWorkspace(work).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks after push and fetch = %v, want none", forks)
	}
	if err := RemoveFork(work, testFork); !errors.Is(err, ErrForkNotRegistered) {
		t.Errorf("RemoveFork() of a removed fork error = %v, want ErrForkNotRegistered", err)
	}
}

func TestGetPushPreview_countsRemoval(t *testing.T) {
	t.Parallel()
	work, _ := newSharedRemote(t)
	writeTestList(t, work)
	pushState(t, work)

	if err := RemoveListMember(work, "social", "following", testMember); err != nil {
		t.Fatalf("RemoveListMember() error = %v", err)
	}

	preview, err := GetPushPreview(work, nil, "origin", false)
	if err != nil {
		t.Fatalf("GetPushPreview() error = %v", err)
	}
	if preview.Refs != 1 {
		t.Errorf("preview.Refs = %d, want 1", preview.Refs)
	}
}

func TestFetchStateRefs_appliesByRule(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	work, other := newSharedRemote(t)
	const ff, ahead, diverged, created = "refs/gitmsg/test/ff", "refs/gitmsg/test/ahead", "refs/gitmsg/test/diverged", "refs/gitmsg/test/created"
	ffBase := commitStateRef(t, other, ff, "ff", "")
	aheadBase := commitStateRef(t, other, ahead, "ahead", "")
	divergedBase := commitStateRef(t, other, diverged, "diverged", "")
	pushStateForced(t, other)
	fetchState(t, work)
	for ref, want := range map[string]string{ff: ffBase, ahead: aheadBase, diverged: divergedBase} {
		if got := localRef(t, work, ref); got != want {
			t.Fatalf("%s after the first fetch = %q, want %q", ref, got, want)
		}
	}

	aheadLocal := commitStateRef(t, work, ahead, "ahead local", aheadBase)
	divergedLocal := commitStateRef(t, work, diverged, "diverged local", divergedBase)
	ffRemote := commitStateRef(t, other, ff, "ff remote", ffBase)
	divergedRemote := commitStateRef(t, other, diverged, "diverged remote", divergedBase)
	createdRemote := commitStateRef(t, other, created, "created", "")
	pushStateForced(t, other)
	fetchState(t, work)

	for ref, want := range map[string]string{ff: ffRemote, ahead: aheadLocal, diverged: divergedRemote, created: createdRemote} {
		if got := localRef(t, work, ref); got != want {
			t.Errorf("%s = %q, want %q", ref, got, want)
		}
	}
	if line := logs.String(); !strings.Contains(line, diverged) || !strings.Contains(line, divergedLocal) {
		t.Errorf("log = %q, want the ref %s and the dropped tip %s", line, diverged, divergedLocal)
	}
}

func TestApplyStateRefs_skipsConcurrentWrite(t *testing.T) {
	work, other := newSharedRemote(t)
	const ref = "refs/gitmsg/test/config"
	local, remote := divergedStateRef(t, work, other, ref)
	concurrent, err := git.CreateCommitTree(work, "concurrent", local)
	if err != nil {
		t.Fatalf("CreateCommitTree() error = %v", err)
	}
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if len(args) > 1 && args[0] == "update-ref" && args[1] == ref {
			if _, err := git.DefaultExec(ctx, workdir, []string{"update-ref", ref, concurrent}); err != nil {
				t.Errorf("concurrent write: %v", err)
			}
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()

	fetchState(t, work)

	if got := localRef(t, work, ref); got != concurrent {
		t.Errorf("%s = %q, want the concurrent write %q, not the remote tip %q", ref, got, concurrent, remote)
	}
}

func TestFetchStateRefs_clearsTheConfigMemo(t *testing.T) {
	t.Parallel()
	work, other := newSharedRemote(t)
	unrelated := initTestRepo(t)
	if _, err := ReadExtConfig(unrelated, "review"); err != nil {
		t.Fatalf("ReadExtConfig() error = %v", err)
	}
	if err := SetExtConfigValue(other, "review", "require-review", "false"); err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}
	pushState(t, other)
	fetchState(t, work)
	if got, _ := GetExtConfigValue(work, "review", "require-review"); got != "false" {
		t.Fatalf("require-review after the first fetch = %q, want false", got)
	}

	if err := SetExtConfigValue(other, "review", "require-review", "true"); err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}
	pushState(t, other)
	fetchState(t, work)

	if got, _ := GetExtConfigValue(work, "review", "require-review"); got != "true" {
		t.Errorf("require-review after the second fetch = %q, want true", got)
	}
	if _, ok := extConfigCache.Load(extConfigKey(unrelated, "review")); !ok {
		t.Error("the fetch of one workdir cleared the config memo of another workdir")
	}
}

func TestReadExtConfig_clearDuringTheReadStoresNoOldValue(t *testing.T) {
	work, other := newSharedRemote(t)
	if err := SetExtConfigValue(other, "review", "require-review", "true"); err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}
	pushState(t, other)
	mustGit(t, work, "fetch", "origin", "refs/gitmsg/*:refs/gitsocial/new/*")
	if err := SetExtConfigValue(work, "review", "require-review", "false"); err != nil {
		t.Fatalf("SetExtConfigValue() error = %v", err)
	}
	InvalidateExtConfig(work, "review")
	cleared := false
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		result, err := git.DefaultExec(ctx, workdir, args)
		if workdir == work && !cleared && slices.Contains(args, extConfigRef("review")) {
			cleared = true
			if _, err := git.DefaultExec(ctx, work, []string{"update-ref", extConfigRef("review"), "refs/gitsocial/new/review/config"}); err != nil {
				t.Errorf("update-ref: %v", err)
			}
			invalidateExtConfigs(work)
		}
		return result, err
	})
	defer restore()
	if got, _ := GetExtConfigValue(work, "review", "require-review"); got != "false" {
		t.Fatalf("require-review of the read that the clear passed = %q, want false", got)
	}
	if got, _ := GetExtConfigValue(work, "review", "require-review"); got != "true" {
		t.Errorf("require-review after the clear = %q, want true", got)
	}
}
