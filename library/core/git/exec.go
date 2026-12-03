// exec.go - Git command execution and output handling
package git

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// gitRedirectEnv are the variables that point git at a repository other than
// the one the caller named. An ambient value overrides cmd.Dir, so under
// `go test` one of these in the environment retargets every
// invocation: a test that builds a temp repo would then commit into whatever
// repo the variable names.
var gitRedirectEnv = []string{
	"GIT_DIR=",
	"GIT_WORK_TREE=",
	"GIT_COMMON_DIR=",
	"GIT_INDEX_FILE=",
	"GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=",
	"GIT_NAMESPACE=",
}

// testIsolationEnv neutralizes the host's git environment when running under
// `go test`: it drops the repo-redirecting variables (they must be removed, not
// blanked — git rejects an empty GIT_DIR rather than ignoring it) and points
// global/system config at /dev/null, so tests don't inherit per-machine state
// like signing keys, aliases, or includeIf overrides. Outside tests the
// environment passes through unchanged. (Credential-helper dialog suppression
// is handled separately by GCM_INTERACTIVE=Never on every invocation.)
func testIsolationEnv(env []string) []string {
	if !testing.Testing() {
		return env
	}
	kept := make([]string, 0, len(env)+2)
	for _, entry := range env {
		if !hasAnyPrefix(entry, gitRedirectEnv) {
			kept = append(kept, entry)
		}
	}
	return append(kept,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
}

// UnsetRedirectEnv removes the repo-redirecting variables from this process's
// own environment. ExecGit strips them per command, but a test that spawns git
// itself inherits os.Environ() untouched, and git exports GIT_DIR to every hook
// it runs: a suite run from the pre-push gate would then build its fixtures
// inside the repository being pushed. Tests call this from TestMain; one that
// wants a redirect sets it explicitly with t.Setenv.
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

// DefaultExec is the real git executor that spawns a subprocess.
func DefaultExec(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
	start := time.Now()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	callEnv, _ := ctx.Value(callEnvKey{}).([]string)
	cmd.Env = envWithS3HelperAlias(append(testIsolationEnv(append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		// Git Credential Manager: don't pop GUI dialogs for fresh auth — cached
		// tokens still work, so private-repo fetches the user already
		// authenticated to keep functioning. Prevents surprise sign-in dialogs
		// when gitsocial fetches external repos the user has no creds for.
		"GCM_INTERACTIVE=Never",
	)), callEnv...))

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

// ExecGitTransferContext runs a transfer command (push/fetch) with the child's
// stderr mirrored to w as it is written, so a remote helper's progress reaches
// the user while the transfer runs instead of sitting in a buffer until it ends.
// The stderr is still captured for the error path. A transfer is a real
// subprocess by definition (there is a remote on the other end), so this does
// not route through the swappable test executor; w nil behaves like ExecGit.
// extraEnv entries ("KEY=value") are appended to the child's environment.
func ExecGitTransferContext(ctx context.Context, workdir string, args []string, w io.Writer, extraEnv ...string) (*ExecResult, error) {
	start := time.Now()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workdir
	cmd.Env = envWithS3HelperAlias(append(testIsolationEnv(append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=Never",
	)), extraEnv...))

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if w != nil {
		cmd.Stderr = io.MultiWriter(&stderr, w)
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
	cmd.Env = envWithS3HelperAlias(testIsolationEnv(append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=Never",
	)))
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
