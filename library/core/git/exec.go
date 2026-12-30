// exec.go - Git command execution and output handling
package git

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// gitRedirectEnv are the variables that point git at a repository other than the directory of a call; each child git starts with none of them, removed and not blank, because git refuses an empty GIT_DIR.
var gitRedirectEnv = []string{
	"GIT_DIR=",
	"GIT_WORK_TREE=",
	"GIT_COMMON_DIR=",
	"GIT_INDEX_FILE=",
	"GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=",
	"GIT_NAMESPACE=",
}

// gitEnv returns the environment of a child git: environ with no redirect variable and no prompt, then the entries of the call and the s3 helper alias; under go test no global or system config, no SSH agent and a helper alias that fails.
func gitEnv(environ []string, underTest bool, extra ...string) []string {
	env := make([]string, 0, len(environ)+len(extra)+4)
	for _, entry := range environ {
		if !hasAnyPrefix(entry, gitRedirectEnv) {
			env = append(env, entry)
		}
	}
	// GCM_INTERACTIVE=Never keeps Git Credential Manager from a sign-in dialog; a cached token still works.
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never")
	if underTest {
		env = slices.DeleteFunc(env, func(entry string) bool { return strings.HasPrefix(entry, "SSH_AUTH_SOCK=") })
		env = append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		// A test binary as the helper runs its suite, so a test process gets a helper that fails.
		return AppendConfigEnv(append(env, extra...), [2]string{"alias.remote-s3", "!false"})
	}
	return envWithS3HelperAlias(append(env, extra...))
}

// UnsetRedirectEnv removes the redirect variables from the environment of the process, for the git processes that it starts outside this package; the CLI root hook and each TestMain call it.
func UnsetRedirectEnv() {
	for _, prefix := range gitRedirectEnv {
		os.Unsetenv(strings.TrimSuffix(prefix, "="))
	}
}

// hasAnyPrefix reports whether s starts with any of the given prefixes.
func hasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// s3HelperAlias returns the git alias that resolves s3:// remotes by running
// this binary as the remote helper: git spawns helpers as the subcommand
// `git remote-s3`, which goes through alias resolution, so no git-remote-s3
// file is ever needed. Empty when the executable path can't be determined.
var s3HelperAlias = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		log.Debug("s3 helper alias disabled: cannot locate executable", "error", err)
		return ""
	}
	return `!"` + exe + `" __git-remote-s3`
})

// envWithS3HelperAlias adds alias.remote-s3 to the environment through GIT_CONFIG_*, after the entries already there.
func envWithS3HelperAlias(env []string) []string {
	alias := s3HelperAlias()
	if alias == "" {
		return env
	}
	return AppendConfigEnv(env, [2]string{"alias.remote-s3", alias})
}

// AppendConfigEnv adds git config key-value pairs to env through GIT_CONFIG_*, numbered after the entries already there.
func AppendConfigEnv(env []string, pairs ...[2]string) []string {
	count, countIdx := 0, -1
	for i, entry := range env {
		if value, ok := strings.CutPrefix(entry, "GIT_CONFIG_COUNT="); ok {
			countIdx = i
			if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
				count = parsed
			}
		}
	}
	for i, pair := range pairs {
		env = append(env,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", count+i, pair[0]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count+i, pair[1]),
		)
	}
	countEntry := fmt.Sprintf("GIT_CONFIG_COUNT=%d", count+len(pairs))
	if countIdx >= 0 {
		env[countIdx] = countEntry
		return env
	}
	return append(env, countEntry)
}

// configEnv returns the GIT_CONFIG_* entries that give one git call more config pairs, numbered after those of the process environment.
func configEnv(pairs ...[2]string) []string {
	var count []string
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_CONFIG_COUNT=") {
			count = append(count, entry)
		}
	}
	return AppendConfigEnv(count, pairs...)
}

var gitTimeout = 30 * time.Second

// SetTimeout overrides the default git command timeout.
func SetTimeout(d time.Duration) { gitTimeout = d }

// ExecFunc executes a git command and returns the result.
type ExecFunc func(ctx context.Context, workdir string, args []string) (*ExecResult, error)

var (
	executorMu sync.RWMutex
	executor   ExecFunc = DefaultExec
)

// SetExecutor replaces the git executor for testing. Returns a restore function.
func SetExecutor(fn ExecFunc) func() {
	executorMu.Lock()
	prev := executor
	executor = fn
	executorMu.Unlock()
	return func() {
		executorMu.Lock()
		executor = prev
		executorMu.Unlock()
	}
}

// callEnvKey is the context key of the extra environment of one git call.
type callEnvKey struct{}

// withCallEnv returns a context that gives the git process of one call the extra environment entries ("KEY=value").
func withCallEnv(ctx context.Context, env ...string) context.Context {
	return context.WithValue(ctx, callEnvKey{}, env)
}

// callStdinKey is the context key of the standard input of one git call.
type callStdinKey struct{}

// withCallStdin returns a context that gives the git process of one call the text as its standard input.
func withCallStdin(ctx context.Context, text string) context.Context {
	return context.WithValue(ctx, callStdinKey{}, text)
}

// DefaultExec is the real git executor that spawns a subprocess.
func DefaultExec(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
	start := time.Now()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	callEnv, _ := ctx.Value(callEnvKey{}).([]string)
	cmd.Env = gitEnv(os.Environ(), testing.Testing(), callEnv...)
	if stdin, ok := ctx.Value(callStdinKey{}).(string); ok {
		cmd.Stdin = strings.NewReader(stdin)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	duration := time.Since(start)

	if err != nil {
		exitCode := 1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		log.Debug("git command failed", "args", argsForOutput(args), "duration_ms", duration.Milliseconds(), "exit_code", exitCode)
		return nil, &GitError{
			Op:     "git " + strings.Join(argsForOutput(args), " "),
			Args:   args,
			Err:    ErrGitExec,
			Stderr: strings.TrimSpace(stderr.String()),
			Stdout: strings.TrimSpace(stdout.String()),
			Code:   exitCode,
		}
	}

	log.Debug("git command", "args", argsForOutput(args), "duration_ms", duration.Milliseconds())
	return &ExecResult{
		Stdout: strings.TrimSpace(stdout.String()),
		Stderr: strings.TrimSpace(stderr.String()),
	}, nil
}

// argsForOutput returns a copy of the arguments of a git command for a log line or an error text, each URL with no user information.
func argsForOutput(args []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = protocol.WithoutUserInformation(arg)
	}
	return out
}

// DeferMaintenanceEnv tells the s3 remote helper to skip its end-of-push bucket
// maintenance. Set on every transfer of a push run but the last, which runs it once.
const DeferMaintenanceEnv = "GITSOCIAL_S3_DEFER_MAINTENANCE"

// ExecGitTransferContext runs a transfer (push or fetch) as a real process and copies its stderr to errTo and its stdout to outTo while it runs; a nil writer gets no copy, and one writer for both must accept writes of two goroutines, as a file does.
func ExecGitTransferContext(ctx context.Context, workdir string, args []string, errTo, outTo io.Writer, extraEnv ...string) (*ExecResult, error) {
	start := time.Now()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	cmd.Env = gitEnv(os.Environ(), testing.Testing(), extraEnv...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if errTo != nil {
		cmd.Stderr = io.MultiWriter(&stderr, errTo)
	}
	// A pre-push hook writes to the stdout of git, so the copy shows what the hook prints while it runs.
	if outTo != nil {
		cmd.Stdout = io.MultiWriter(&stdout, outTo)
	}

	err := cmd.Run()
	duration := time.Since(start)
	if err != nil {
		exitCode := 1
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		log.Debug("git transfer failed", "args", argsForOutput(args), "duration_ms", duration.Milliseconds(), "exit_code", exitCode)
		return nil, &GitError{
			Op:     "git " + strings.Join(argsForOutput(args), " "),
			Args:   args,
			Err:    ErrGitExec,
			Stderr: strings.TrimSpace(stderr.String()),
			Code:   exitCode,
		}
	}
	log.Debug("git transfer", "args", argsForOutput(args), "duration_ms", duration.Milliseconds())
	return &ExecResult{Stdout: strings.TrimSpace(stdout.String()), Stderr: strings.TrimSpace(stderr.String())}, nil
}

// ExecGit executes a git command and returns stdout/stderr.
func ExecGit(workdir string, args []string) (*ExecResult, error) {
	return ExecGitContext(context.Background(), workdir, args)
}

// ExecGitContext executes a git command with context for cancellation.
func ExecGitContext(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, gitTimeout)
		defer cancel()
	}
	executorMu.RLock()
	fn := executor
	executorMu.RUnlock()
	return fn(ctx, workdir, args)
}

// execGitSimple executes a git command and returns only stdout.
func execGitSimple(workdir string, args []string) (string, error) {
	result, err := ExecGit(workdir, args)
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// execGitWithStdin executes a git command with data piped to stdin and returns stdout, also with the error of a failed command.
func execGitWithStdin(workdir string, args []string, stdin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	cmd.Env = gitEnv(os.Environ(), testing.Testing())
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(stdout.String()), &GitError{
			Op:     "git " + strings.Join(argsForOutput(args), " "),
			Args:   args,
			Err:    ErrGitExec,
			Stderr: strings.TrimSpace(stderr.String()),
		}
	}
	return strings.TrimSpace(stdout.String()), nil
}
