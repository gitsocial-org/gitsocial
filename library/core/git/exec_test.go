// exec_test.go - Tests for the environment handed to git subprocesses
package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/log"
)

// TestExecGitIgnoresAmbientGitDir: a commit goes to the directory of the call, not to the repository of an ambient GIT_DIR and GIT_WORK_TREE.
func TestExecGitIgnoresAmbientGitDir(t *testing.T) {
	bystander := initTestRepo(t)
	target := initTestRepo(t)
	bystanderHead := revParse(t, bystander, "HEAD")

	t.Setenv("GIT_DIR", filepath.Join(bystander, ".git"))
	t.Setenv("GIT_WORK_TREE", bystander)

	hash, err := CreateCommit(target, CommitOptions{Message: "target commit", AllowEmpty: true})
	if err != nil {
		t.Fatalf("CreateCommit() error = %v", err)
	}
	if got := revParse(t, target, "HEAD"); got != revParse(t, target, hash) {
		t.Errorf("target HEAD = %s, want the new commit %s", got, hash)
	}
	if got := revParse(t, bystander, "HEAD"); got != bystanderHead {
		t.Errorf("bystander HEAD = %s, want %s unchanged (ambient GIT_DIR redirected the commit)", got, bystanderHead)
	}
}

// TestWriteRefIgnoresAmbientGitDir: a ref write goes to the directory of the call, not to the repository of an ambient GIT_DIR.
func TestWriteRefIgnoresAmbientGitDir(t *testing.T) {
	bystander := initTestRepo(t)
	target := initTestRepo(t)
	hash := revParse(t, target, "HEAD")

	t.Setenv("GIT_DIR", filepath.Join(bystander, ".git"))

	if err := WriteRef(target, "refs/gitmsg/social/config", hash); err != nil {
		t.Fatalf("WriteRef() error = %v", err)
	}
	if _, err := ExecGit(target, []string{"rev-parse", "--verify", "refs/gitmsg/social/config"}); err != nil {
		t.Errorf("target is missing the ref that was just written: %v", err)
	}
	if _, err := ExecGit(bystander, []string{"rev-parse", "--verify", "refs/gitmsg/social/config"}); err == nil {
		t.Error("bystander gained refs/gitmsg/social/config (ambient GIT_DIR redirected the write)")
	}
}

// TestDefaultExec_noUserInformationInTheLog: the debug line of a git command and of a failed one, and the text of its error, print a URL argument with no user information.
func TestDefaultExec_noUserInformationInTheLog(t *testing.T) {
	var out strings.Builder
	log.Init(log.Config{Level: log.LevelDebug, Output: &out})
	defer log.Init(log.Config{Level: log.LevelInfo})
	for url, clean := range map[string]string{"https://user:tok@example.invalid/o/r": "https://example.invalid/o/r", "s3://key:tok@s3.example.invalid/b/r": "s3://s3.example.invalid/b/r"} {
		out.Reset()
		file := filepath.Join(t.TempDir(), "config")
		if _, err := DefaultExec(context.Background(), t.TempDir(), []string{"config", "--file", file, "remote.o.url", url}); err != nil {
			t.Fatalf("git config: %v", err)
		}
		_, err := DefaultExec(context.Background(), t.TempDir(), []string{"config", "--file", file, "--get", "remote.none.url", url})
		if err == nil {
			t.Fatal("git config --get of no key: want an error")
		}
		if text := out.String() + err.Error(); strings.Contains(text, "tok") || strings.Count(text, clean) != 3 {
			t.Errorf("the log and the error = %q, want %s three times with no user information", text, clean)
		}
	}
}

// TestGitEnv_removesTheRedirectVariables: the environment of a child git has no redirect variable in the product and under go test, the global and system config at /dev/null only under go test, and the entries of the call after the removal.
func TestGitEnv_removesTheRedirectVariables(t *testing.T) {
	environ := []string{"HOME=/home/u", "GIT_DIR=.git", "GIT_WORK_TREE=/w", "GIT_COMMON_DIR=/c", "GIT_INDEX_FILE=/i", "GIT_OBJECT_DIRECTORY=/o", "GIT_ALTERNATE_OBJECT_DIRECTORIES=/a", "GIT_NAMESPACE=n", "GIT_DIRECTORY_X=kept"}
	for _, underTest := range []bool{false, true} {
		env := gitEnv(environ, underTest, "GIT_DIR=/call")
		for _, entry := range env {
			if hasAnyPrefix(entry, gitRedirectEnv) && entry != "GIT_DIR=/call" {
				t.Errorf("underTest=%v: the environment has %s, want no redirect variable of the parent", underTest, entry)
			}
		}
		for _, want := range []string{"HOME=/home/u", "GIT_DIRECTORY_X=kept", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never", "GIT_DIR=/call"} {
			if !slices.Contains(env, want) {
				t.Errorf("underTest=%v: the environment has no %s", underTest, want)
			}
		}
		if got := slices.Contains(env, "GIT_CONFIG_GLOBAL=/dev/null") && slices.Contains(env, "GIT_CONFIG_SYSTEM=/dev/null"); got != underTest {
			t.Errorf("underTest=%v: the global and system config at /dev/null = %v", underTest, got)
		}
	}
}

// TestGitEnv_noAgentUnderTest: under go test the environment of a child git has no SSH_AUTH_SOCK, so a test that signs sends nothing to an agent; the product keeps it.
func TestGitEnv_noAgentUnderTest(t *testing.T) {
	environ := []string{"HOME=/home/u", "SSH_AUTH_SOCK=/tmp/agent.sock"}
	for _, underTest := range []bool{false, true} {
		if got := slices.Contains(gitEnv(environ, underTest), "SSH_AUTH_SOCK=/tmp/agent.sock"); got == underTest {
			t.Errorf("underTest=%v: the environment has SSH_AUTH_SOCK = %v", underTest, got)
		}
	}
}

// TestGitEnv_noHelperOfATestBinary: under go test the s3 helper alias is a command that fails and no entry names the test binary, which runs its suite and speaks no helper protocol; the product has the alias of its binary.
func TestGitEnv_noHelperOfATestBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, underTest := range []bool{false, true} {
		env := gitEnv([]string{"HOME=/home/u"}, underTest)
		namesBinary := slices.ContainsFunc(env, func(entry string) bool { return strings.Contains(entry, exe) })
		if namesBinary == underTest {
			t.Errorf("underTest=%v: an entry names the binary = %v", underTest, namesBinary)
		}
		if got := slices.Contains(env, "GIT_CONFIG_VALUE_0=!false"); got != underTest {
			t.Errorf("underTest=%v: the helper alias is a command that fails = %v", underTest, got)
		}
	}
}
