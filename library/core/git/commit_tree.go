// commit_tree.go - The one writer of a tree commit: its tree, parents, message, author time and signing
package git

import (
	"context"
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
}

// BranchCommit is one message on a branch: the commit keeps the tree of the branch tip.
type BranchCommit struct {
	Branch     string
	Message    string
	AuthorTime time.Time // zero is the time that git gives
	Signing    Signing
}

// CommitTree writes a commit of a tree and returns its full hash; a commit with no signing value is an error.
func CommitTree(workdir string, c TreeCommit) (string, error) {
	if c.Signing != Unsigned {
		return "", fmt.Errorf("%w: no signing value", ErrGitCommit)
	}
	args := []string{"commit-tree", c.Tree, "-m", c.Message}
	for _, parent := range c.Parents {
		args = append(args, "-p", parent)
	}
	ctx := context.Background()
	if !c.AuthorTime.IsZero() {
		ctx = withCallEnv(ctx, fmt.Sprintf("GIT_AUTHOR_DATE=@%d +0000", c.AuthorTime.Unix()))
	}
	result, err := ExecGitContext(ctx, workdir, args)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}
