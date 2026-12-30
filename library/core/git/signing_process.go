// signing_process.go - The git process that can sign a commit: no terminal, no prompt and a bound wait
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// Signed writes a tree commit with a signature of the key of the git config.
const Signed Signing = 2

// ErrSign is the error of a signature that fails; no commit is written.
var ErrSign = errors.New("the commit was not signed")

// SignHint is the hint of a failed signature of a write.
const SignHint = "unlock the key with ssh-add, or run git config commit.gpgsign false"

// errSignTimeout marks a signing process that the git timeout stopped.
var errSignTimeout = errors.New("the signing program did not answer")

// signWaitDelay bounds the wait for the pipes after the end of the git process, which a signing program can hold.
const signWaitDelay = time.Second

// signingCommand returns the git process that can sign a commit: a session of its own, no GPG_TTY, an askpass program that fails and a wait delay, so no signing program waits at a prompt.
func signingCommand(ctx context.Context, workdir string, args []string, extra ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	env := slices.DeleteFunc(gitEnv(os.Environ(), testing.Testing(), extra...), func(entry string) bool {
		return strings.HasPrefix(entry, "GPG_TTY=") || strings.HasPrefix(entry, "SSH_ASKPASS=") || strings.HasPrefix(entry, "SSH_ASKPASS_REQUIRE=")
	})
	cmd.Env = append(env, "SSH_ASKPASS=/usr/bin/false", "SSH_ASKPASS_REQUIRE=force")
	cmd.SysProcAttr = ownSession()
	cmd.Cancel = func() error { return stopSession(cmd.Process) }
	cmd.WaitDelay = signWaitDelay
	return cmd
}

// runSigning runs the signing process with the text on its standard input and the git timeout, and returns its output, or a GitError with its standard error.
func runSigning(workdir string, args []string, stdin string, extra ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := signingCommand(ctx, workdir, args, extra...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errSignTimeout
		}
		code := 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		return "", &GitError{
			Op:     "git " + strings.Join(argsForOutput(args), " "),
			Args:   args,
			Err:    ErrGitExec,
			Stderr: strings.TrimSpace(stderr.String()),
			Stdout: strings.TrimSpace(stdout.String()),
			Code:   code,
		}
	}
	return strings.TrimSpace(stdout.String()), nil
}

// signError returns ErrSign for a signing process that failed: the time limit at a timeout, else the error of git with the hint.
func signError(err error, hint string) error {
	if errors.Is(err, errSignTimeout) {
		return fmt.Errorf("%w: %w in %s", ErrSign, errSignTimeout, gitTimeout)
	}
	return fmt.Errorf("%s: %w: %s", strings.ReplaceAll(gitErrorText(err), "\n", ": "), ErrSign, hint)
}

// CheckSign writes one signed commit of the empty tree with no ref and returns its hash, so a write of several steps can fail before its first change; a failure has the hint of the caller, and the object is in no push.
func CheckSign(workdir, hint string) (string, error) {
	return CommitTree(workdir, TreeCommit{Tree: emptyTree, Message: "signature check", Signing: Signed, SignHint: hint})
}
