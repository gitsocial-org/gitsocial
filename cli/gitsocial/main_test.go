// main_test.go - package-wide test environment isolation and the in-process CLI runner.
package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// Test-only state: the isolated HOME every run uses and the one CLI build the child-process tests share.
var (
	cliBuildOnce   sync.Once
	harnessRoot    string
	cliBinaryPath  string
	cliBuildOutput string
	cliBuildErr    error
	harnessHome    string
	hostHome       string
	coverDir       string
)

// TestMain points HOME and the XDG paths at an isolated directory, then strips
// the two variables a `gitsocial push` leaves in the environment of the gate it
// triggers (push -> git push -> pre-push hook -> scripts/check.sh), both of
// which these tests are sensitive to:
//
//   - the repo-redirecting variables, GIT_DIR above all, which git exports to
//     every hook. These tests build fixture repositories by spawning git
//     themselves, and a redirect overrides `git -C dir`, so the fixtures would
//     init, add and commit into the repository being pushed.
//   - GITSOCIAL_S3_DEFER_MAINTENANCE, which the CLI reads to skip its post-push
//     bucket maintenance, hollowing out every assertion about the site and refs
//     that push is supposed to write.
//
// A test that wants either set does so itself with t.Setenv.
func TestMain(m *testing.M) {
	git.UnsetRedirectEnv()
	os.Unsetenv(git.DeferMaintenanceEnv)
	if err := setupHarnessHome(); err != nil {
		fmt.Fprintf(os.Stderr, "harness home: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	// os.Exit skips deferred calls, so the shared harness directory goes here.
	if harnessRoot != "" {
		os.RemoveAll(harnessRoot) // a failed removal leaves a temp dir, nothing more
	}
	os.Exit(code)
}

// setupHarnessHome creates the harness directory, points the process environment at it, gives each child binary a closed proxy, a global git config of the harness with only an identity and no system config, and removes the SSH agent and each variable that names a GitSocial path outside it.
func setupHarnessHome() error {
	root, err := os.MkdirTemp("", "gitsocial-cli-test-*")
	if err != nil {
		return err
	}
	harnessRoot = root
	harnessHome = filepath.Join(harnessRoot, "home")
	hostHome = os.Getenv("HOME")
	if err := os.MkdirAll(harnessHome, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(harnessGitConfig(), []byte("[user]\n\tname = Harness\n\temail = harness@example.test\n"), 0o644); err != nil {
		return err
	}
	proxy, err := closedLocalAddress()
	if err != nil {
		return err
	}
	for key, value := range map[string]string{
		"HOME":                harnessHome,
		"XDG_CONFIG_HOME":     filepath.Join(harnessHome, ".config"),
		"XDG_CACHE_HOME":      filepath.Join(harnessHome, ".cache"),
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_CONFIG_GLOBAL":   harnessGitConfig(),
		"GIT_CONFIG_NOSYSTEM": "1",
		"HTTPS_PROXY":         proxy,
		"https_proxy":         proxy,
		"HTTP_PROXY":          proxy,
		"http_proxy":          proxy,
		"NO_PROXY":            "127.0.0.1,localhost",
	} {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	for _, key := range []string{"GITSOCIAL_PERSONAL_REPO", "GITSOCIAL_CACHE_DIR", "MEMO_SESSION_DIR", "SSH_AUTH_SOCK"} {
		if err := os.Unsetenv(key); err != nil {
			return err
		}
	}
	return setupCoverDir()
}

// closedLocalAddress returns the URL of a loopback port that nothing listens on, the proxy of each child binary, so a child sends no request to a network host.
func closedLocalAddress() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen on a loopback port: %w", err)
	}
	address := "http://" + listener.Addr().String()
	return address, listener.Close()
}

// setupCoverDir points the child processes at the directory a coverage run names in GITSOCIAL_COVERDIR.
func setupCoverDir() error {
	dir := os.Getenv("GITSOCIAL_COVERDIR")
	if dir == "" {
		return nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	coverDir = abs
	// Every child inherits GOCOVERDIR, so a -cover build writes its counters there.
	return os.Setenv("GOCOVERDIR", abs)
}

// runInProcess runs the command tree in the test process and returns stdout, stderr and the exit code.
func runInProcess(t *testing.T, dir, cacheDir string, args ...string) (string, string, int) {
	t.Helper()
	return runInProcessStdin(t, dir, cacheDir, "", args...)
}

// runInProcessStdin is runInProcess with stdin read from a string.
func runInProcessStdin(t *testing.T, dir, cacheDir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	// The cache is a singleton, so --cache-dir only lands on a fresh open.
	cache.Reset()
	var outBuf, errBuf strings.Builder

	// A fresh tree per run: each tree carries its own flag values.
	root := buildRootCmd()
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(stdin))
	args = append([]string{"-C", dir, "--cache-dir", cacheDir}, args...)
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	printUnprintedError(&outBuf, &errBuf, args, cmd, err)

	return outBuf.String(), errBuf.String(), exitCode(err)
}

// cliBinary returns the gitsocial binary, building it once per test run.
func cliBinary(t *testing.T) string {
	t.Helper()
	cliBuildOnce.Do(buildCLIBinary)
	if cliBuildErr != nil {
		t.Fatalf("build gitsocial binary: %v\n%s", cliBuildErr, cliBuildOutput)
	}
	return cliBinaryPath
}

// buildCLIBinary builds the CLI into the harness directory.
func buildCLIBinary() {
	// The helper tests put this directory on PATH, so it holds the binary alone.
	binDir := filepath.Join(harnessRoot, "bin")
	if cliBuildErr = os.MkdirAll(binDir, 0o755); cliBuildErr != nil {
		return
	}
	cliBinaryPath = filepath.Join(binDir, "gitsocial")
	args := []string{"build"}
	if coverDir != "" {
		// A coverage run instruments every package, so the child credits the library too.
		args = append(args, "-cover", "-coverpkg=github.com/gitsocial-org/gitsocial/...")
	}
	args = append(args, "-o", cliBinaryPath, ".")
	build := exec.Command("go", args...)
	// The build cache and the module cache live under the host's HOME.
	build.Env = append(os.Environ(), "HOME="+hostHome)
	out, err := build.CombinedOutput()
	if err != nil {
		cliBuildErr, cliBuildOutput = err, string(out)
	}
}

// fullTierOnly skips the test unless GITSOCIAL_TEST_FULL=1 (scripts/check.sh without --quick).
func fullTierOnly(t *testing.T) {
	t.Helper()
	if os.Getenv("GITSOCIAL_TEST_FULL") == "" {
		t.Skip("full tier only: GITSOCIAL_TEST_FULL=1")
	}
}

// harnessGitConfig returns the path of the global git config of the harness.
func harnessGitConfig() string {
	return filepath.Join(harnessHome, ".gitconfig")
}

// TestGitEnv_noAgentUnderTest: the test main gives each child binary no SSH_AUTH_SOCK, the global git config of the harness and no system config, so a child that signs sends nothing to an agent and reads no key of the user.
func TestGitEnv_noAgentUnderTest(t *testing.T) {
	if value, ok := os.LookupEnv("SSH_AUTH_SOCK"); ok {
		t.Errorf("SSH_AUTH_SOCK = %q, want none", value)
	}
	for key, want := range map[string]string{"GIT_CONFIG_GLOBAL": harnessGitConfig(), "GIT_CONFIG_NOSYSTEM": "1"} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
