// site_pass_config_test.go - the output of a site pass over the config that the bucket holds
package main

import (
	"os/exec"
	"strings"
	"testing"
)

// runPushStreams runs gitsocial push in a child process and returns its stdout, its stderr and its error.
func runPushStreams(t *testing.T, dir string, env []string, args ...string) (string, string, error) {
	t.Helper()
	push := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", t.TempDir(), "push"}, args...)...)
	push.Env = env
	var stdout, stderr strings.Builder
	push.Stdout, push.Stderr = &stdout, &stderr
	err := push.Run()
	return stdout.String(), stderr.String(), err
}

// linesWith returns the lines of a text that contain a part, with the time of a log line removed.
func linesWith(text, part string) []string {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		if strings.Contains(line, part) {
			if i := strings.Index(line, " level="); strings.HasPrefix(line, "time=") && i > 0 {
				line = line[i+1:]
			}
			lines = append(lines, line)
		}
	}
	return lines
}

// TestSitePass_unreadableConfigOfTheBucket: over a config commit of the bucket that is no JSON object, a push logs the cause one time and ends with it, and push --site-only fails with the cause and no other refusal.
func TestSitePass_unreadableConfigOfTheBucket(t *testing.T) {
	dir, cacheDir, _, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	pushToBucket(t, dir, env, "bucket")
	tip := damageConfig(t, dir, "core")
	cause := "refs/gitmsg/core/config of the bucket holds no JSON object at " + tip[:12] + ": repair the config, then push it"
	stdout, stderr, err := runPushStreams(t, dir, env, "bucket")
	if err != nil {
		t.Fatalf("push: %v\n%s%s", err, stdout, stderr)
	}
	if got := linesWith(stderr, "of the bucket holds no JSON object"); len(got) != 1 || got[0] != `level=WARN msg="read site config" error="`+cause+`"` {
		t.Errorf("push stderr lines of the cause = %q, want one warn line", got)
	}
	if got := linesWith(stdout, "Site:"); len(got) != 1 || got[0] != "Site: failed: "+cause {
		t.Errorf("push stdout site line = %q, want the cause", got)
	}
	stdout, stderr, err = runPushStreams(t, dir, env, "--site-only", "bucket")
	if err == nil {
		t.Fatalf("push --site-only succeeded over a config that cannot be read\n%s%s", stdout, stderr)
	}
	if got := linesWith(stderr, "bucket"); len(got) != 1 || !strings.HasPrefix(got[0], "error: push failed for bucket: rebuild site at s3://") || !strings.HasSuffix(got[0], ": "+cause) {
		t.Errorf("push --site-only stderr lines = %q, want one error line that ends with the cause", got)
	}
}

// TestSitePass_siteOnlyNamesAnUnpushedConfig: push --site-only prints one line when the core config ref of the workspace is not the one of the bucket, none with --json, none for equal tips and none with no local config ref; the pass runs and the exit code is 0.
func TestSitePass_siteOnlyNamesAnUnpushedConfig(t *testing.T) {
	const line = "the site config of the workspace is not in the bucket: run gitsocial push"
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "Old")
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	pushToBucket(t, dir, env, "bucket")
	siteOnly := func(args ...string) (string, string) {
		t.Helper()
		stdout, stderr, err := runPushStreams(t, dir, env, append(args, "--site-only", "bucket")...)
		if err != nil {
			t.Fatalf("push --site-only %v: %v\n%s%s", args, err, stdout, stderr)
		}
		return stdout, stderr
	}
	if _, stderr := siteOnly(); len(linesWith(stderr, line)) != 0 {
		t.Errorf("push --site-only with equal config tips printed %q", linesWith(stderr, line))
	}
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "New")
	stdout, stderr := siteOnly()
	if got := linesWith(stderr, line); len(got) != 1 || got[0] != line {
		t.Errorf("push --site-only over an unpushed config: stderr lines %q, want one line %q\n%s", got, line, stderr)
	}
	if !strings.Contains(stdout, "Site: published") {
		t.Errorf("push --site-only over an unpushed config did not run the pass\n%s", stdout)
	}
	if data, _ := fixture.object("repo/.gitsocial/site/site-config.json"); !strings.Contains(string(data), "Old") || strings.Contains(string(data), "New") {
		t.Errorf("the site took a title that is not pushed: %s", data)
	}
	if _, stderr := siteOnly("--json"); strings.Contains(stderr, line) {
		t.Errorf("push --site-only --json printed the line on stderr\n%s", stderr)
	}
	gitIn(t, dir, env, "update-ref", "-d", "refs/gitmsg/core/config")
	if _, stderr := siteOnly(); strings.Contains(stderr, line) {
		t.Errorf("push --site-only with no local config ref printed the line\n%s", stderr)
	}
}
