// commit_tree.go - The one writer of a tree commit: its tree, parents, message, author time and signing
package git

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Signing says whether a tree commit has a signature; the zero value is no choice, and CommitTree refuses it.
type Signing int

// Unsigned writes a tree commit with no signature.
const Unsigned Signing = 1

// TreeCommit is the content of one commit of a tree.
type TreeCommit struct {
	Tree       string
	Parents    []string
	Message    string
	AuthorTime time.Time // zero is the time that git gives
	Signing    Signing
	SignHint   string // the hint of a failed signature; empty is SignHint
}

// BranchCommit is one message on a branch: the commit keeps the tree of the branch tip.
type BranchCommit struct {
	Branch     string
	Message    string
	AuthorTime time.Time // zero is the time that git gives
	Signing    Signing
}

// CommitTree writes a commit of a tree and returns its full hash; a commit with no signing value is an error, and a signature that fails is ErrSign with no commit.
func CommitTree(workdir string, c TreeCommit) (string, error) {
	if c.Signing != Unsigned && c.Signing != Signed {
		return "", fmt.Errorf("%w: no signing value", ErrGitCommit)
	}
	args := []string{"commit-tree", c.Tree}
	for _, parent := range c.Parents {
		args = append(args, "-p", parent)
	}
	message := c.Message
	if message != "" && !strings.HasSuffix(message, "\n") {
		message += "\n"
	}
	var env []string
	if !c.AuthorTime.IsZero() {
		env = append(env, fmt.Sprintf("GIT_AUTHOR_DATE=@%d +0000", c.AuthorTime.Unix()))
	}
	if c.Signing == Signed {
		hash, err := runSigning(workdir, append(args, "-S"), message, env...)
		if err != nil {
			return "", signError(err, cmp.Or(c.SignHint, SignHint))
		}
		return hash, nil
	}
	result, err := ExecGitContext(withCallStdin(withCallEnv(context.Background(), env...), message), workdir, args)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}

// gitErrorText returns the standard error of a failed git process, or the text of the error.
func gitErrorText(err error) string {
	var gitErr *GitError
	if errors.As(err, &gitErr) && gitErr.Stderr != "" {
		return gitErr.Stderr
	}
	return err.Error()
}
