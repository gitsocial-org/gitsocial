// commit_message_test.go - The message of a commit goes to git on standard input with the bytes of the argument form
package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fixCommitDates gives each commit of a test the same author and committer date.
func fixCommitDates(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_DATE", "@1700000000 +0000")
	t.Setenv("GIT_COMMITTER_DATE", "@1700000100 +0000")
}

// headHash returns the full hash of HEAD.
func headHash(t *testing.T, dir string) string {
	t.Helper()
	hash, err := CommitHash(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// TestCommitTree_equalsTheArgumentForm: CommitTree writes the commit of git commit-tree -m, signed and unsigned; the long row has two -m paragraphs, each under the limit of one argument on Linux.
func TestCommitTree_equalsTheArgumentForm(t *testing.T) {
	fixCommitDates(t)
	dir, _ := setupSSHSigningRepo(t)
	parent, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Message: "parent", Signing: Unsigned})
	if err != nil {
		t.Fatal(err)
	}
	paragraph := strings.Repeat("m", 99_999)
	for _, row := range []struct {
		name       string
		paragraphs []string
	}{
		{"no line feed", []string{"one line"}},
		{"one line feed", []string{"one line\n"}},
		{"two line feeds", []string{"one line\n\n"}},
		{"header", []string{"Subject\n\nBody.\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""}},
		{"CRLF", []string{"Subject\r\n\r\nBody\r\n"}},
		{"CR at the end", []string{"Subject\r"}},
		{"outer spaces", []string{"  \n Subject\n\n# body  \n  "}},
		{"empty", []string{""}},
		{"200,000 bytes", []string{paragraph, paragraph}},
	} {
		for _, signing := range []Signing{Unsigned, Signed} {
			args := []string{"commit-tree", EmptyTreeHash, "-p", parent}
			for _, text := range row.paragraphs {
				args = append(args, "-m", text)
			}
			if signing == Signed {
				args = append(args, "-S")
			}
			want, err := execGitSimple(dir, args)
			if err != nil {
				t.Fatalf("%s: git commit-tree -m: %v", row.name, err)
			}
			got, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Parents: []string{parent}, Message: strings.Join(row.paragraphs, "\n\n"), Signing: signing})
			if err != nil || got != want {
				t.Errorf("%s, signing %d: CommitTree() = %q, %v, want %q", row.name, signing, got, err, want)
			}
		}
	}
	authored, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Parents: []string{parent}, Message: "one line", AuthorTime: time.Unix(1600000000, 0), Signing: Unsigned})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_AUTHOR_DATE", "@1600000000 +0000")
	if want, err := execGitSimple(dir, []string{"commit-tree", EmptyTreeHash, "-p", parent, "-m", "one line"}); err != nil || authored != want {
		t.Errorf("author time: CommitTree() = %q, want %q, %v", authored, want, err)
	}
}

// TestGitCommit_equalsTheArgumentForm: CreateCommit and CommitIndex write the commit of git commit -m.
func TestGitCommit_equalsTheArgumentForm(t *testing.T) {
	fixCommitDates(t)
	dir := initTestRepo(t)
	base := headHash(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{"one line", "Subject\n\n# a heading\n\nBody.  \n\n\n\nGitMsg: ext=\"social\"; v=\"0.1.0\"\n\n", "\n  Subject\r\n\r\nBody\r\n"} {
		write := func(name string, commit func() error) string {
			if _, err := ExecGit(dir, []string{"reset", "-q", "--soft", base}); err != nil {
				t.Fatal(err)
			}
			if err := StageFiles(dir, []string{"file"}); err != nil {
				t.Fatal(err)
			}
			if err := commit(); err != nil {
				t.Fatalf("%s of %q: %v", name, message, err)
			}
			return headHash(t, dir)
		}
		want := write("git commit -m", func() error {
			_, err := ExecGit(dir, []string{"commit", "-m", message})
			return err
		})
		if got := write("CreateCommit", func() error {
			_, err := CreateCommit(dir, CommitOptions{Message: message})
			return err
		}); got != want {
			t.Errorf("CreateCommit of %q = %q, want %q", message, got, want)
		}
		if got := write("CommitIndex", func() error {
			_, err := CommitIndex(dir, message)
			return err
		}); got != want {
			t.Errorf("CommitIndex of %q = %q, want %q", message, got, want)
		}
	}
}

// TestCommitTree_longMessage: a message over the limit of one argument on Linux, and one over the limit of all arguments on macOS, is in the commit in full.
func TestCommitTree_longMessage(t *testing.T) {
	dir, _ := setupSSHSigningRepo(t)
	for _, size := range []int{300_000, 1_200_000} {
		message := "Subject\n\n" + strings.Repeat("0123456789abcde\n", size/16) + "end"
		for _, signing := range []Signing{Unsigned, Signed} {
			hash, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Message: message, Signing: signing})
			if err != nil {
				t.Errorf("CommitTree of %d bytes, signing %d: %.200s", size, signing, err)
				continue
			}
			if got, err := GetCommitMessage(dir, hash); err != nil || got != message {
				t.Errorf("the message of %d bytes, signing %d, has %d bytes, want %d, %v", size, signing, len(got), len(message), err)
			}
		}
	}
}

// TestCommitMessage_notInTheArguments: the executor gets no message in the arguments of an unsigned tree commit and of a git commit.
func TestCommitMessage_notInTheArguments(t *testing.T) {
	dir := initTestRepo(t)
	restore := SetExecutor(func(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
		if slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, "a message") }) {
			t.Errorf("git %q has the message in its arguments", args)
		}
		return DefaultExec(ctx, workdir, args)
	})
	defer restore()
	if _, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Message: "a message", Signing: Unsigned}); err != nil {
		t.Error(err)
	}
	if _, err := CreateCommit(dir, CommitOptions{Message: "a message", AllowEmpty: true}); err != nil {
		t.Error(err)
	}
}
