// default_branch_test.go - Tests of the known default branch of a repository
package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// runFixtureScript runs a shell script in dir with a fixed author and committer, and fails the test on an error.
func runFixtureScript(t *testing.T, dir, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test User", "GIT_AUTHOR_EMAIL=test@test.com", "GIT_COMMITTER_NAME=Test User", "GIT_COMMITTER_EMAIL=test@test.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture script in %s: %v\n%s\n%s", dir, err, script, out)
	}
}

// defaultBranchUpstreams makes the bare upstream repositories of the fixtures in a new directory, each with its HEAD branch and more branches.
func defaultBranchUpstreams(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	runFixtureScript(t, root, `
mk() {
  n=$1; h=$2; shift 2
  git init -q -b $h _w_$n && (cd _w_$n && git commit -q --allow-empty -m c1 && for b in "$@"; do git branch -q $b; done)
  git clone -q --bare _w_$n _$n.git
}
mk upmain main dev
mk upboth main master
mk uptrunk trunk main
mk upsocial gitmsg/social main dev
mk upmaster master main
mk upslash release/1.x main
mk upother trunk dev
`)
	return root
}

// defaultBranchFixture makes one fixture repository below the upstreams and returns its directory.
func defaultBranchFixture(t *testing.T, root, name, script string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runFixtureScript(t, dir, script)
	return dir
}

// contentBranchOriginHead clones an upstream whose HEAD is gitmsg/social, with a local main and gitmsg/social.
const contentBranchOriginHead = `git clone -q ../_upsocial.git . && git switch -q main && git branch -q dev origin/dev`

// TestDefaultBranch_ignoresAContentBranch: an origin HEAD that names a gitmsg/* branch is no default branch, so main is the default.
func TestDefaultBranch_ignoresAContentBranch(t *testing.T) {
	t.Parallel()
	dir := defaultBranchFixture(t, defaultBranchUpstreams(t), "content-head", contentBranchOriginHead)
	branch, err := DefaultBranch(dir)
	if err != nil {
		t.Fatalf("DefaultBranch() error = %v", err)
	}
	if branch != "main" {
		t.Errorf("DefaultBranch() = %q, want main: a gitmsg/* branch is never the default", branch)
	}
}

// TestDefaultBranch_eachFixture: the reader gives the known default branch among the local branches of each fixture repository; a gitmsg/* origin HEAD gives no default, and a name counts only when it is equal to a branch name, so a name that differs by case or that only a loose spelling of git resolves is no default.
func TestDefaultBranch_eachFixture(t *testing.T) {
	t.Parallel()
	root := defaultBranchUpstreams(t)
	for _, c := range []struct{ name, script, want string }{
		{"main-only-on-origin", `git clone -q ../_upmain.git . && git switch -q dev && git branch -q -D main`, ""},
		{"local-master-origin-main-and-master", `git init -q -b master . && git commit -q --allow-empty -m c && git remote add origin ../_upboth.git && git fetch -q origin`, "master"},
		{"origin-head-trunk-no-local-trunk", `git clone -q ../_uptrunk.git . && git switch -q main && git branch -q -D trunk`, "main"},
		{"origin-head-content-local-both", contentBranchOriginHead, "main"},
		{"origin-head-content-ahead", `git clone -q ../_upsocial.git . && git commit -q --allow-empty -m post && git switch -q main && git commit -q --allow-empty -m code`, "main"},
		{"origin-head-content-only-on-origin", `git clone -q ../_upsocial.git . && git switch -q main && git branch -q -D gitmsg/social`, "main"},
		{"only-other-names", `git init -q -b beta . && git commit -q --allow-empty -m c && git branch -q alpha`, ""},
		{"detached", `git clone -q ../_upmain.git . && git checkout -q --detach`, "main"},
		{"empty", `git init -q -b main .`, ""},
		{"bare-clone", `git clone -q --bare ../_upmain.git .`, "main"},
		{"dangling-origin-head-local-release", `git init -q -b main . && git commit -q --allow-empty -m c && git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/release && git branch -q release`, "release"},
		{"dangling-origin-head-no-local", `git init -q -b main . && git commit -q --allow-empty -m c && git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/release`, "main"},
		{"dangling-after-prune", `git clone -q ../_uptrunk.git . && git branch -q main origin/main && git update-ref -d refs/remotes/origin/trunk`, "trunk"},
		{"remote-upstream-trunk", `git clone -q -o upstream ../_upother.git .`, ""},
		{"remote-upstream-main", `git clone -q -o upstream ../_upmain.git .`, "main"},
		{"local-main-and-master", `git init -q -b master . && git commit -q --allow-empty -m c && git branch -q main`, "main"},
		{"origin-head-master-local-main-and-master", `git clone -q ../_upmaster.git . && git branch -q main origin/main`, "master"},
		{"case-Main-loose", `git init -q -b Main . && git commit -q --allow-empty -m c`, ""},
		{"case-Main-packed", `git init -q -b Main . && git commit -q --allow-empty -m c && git pack-refs --all`, ""},
		{"case-Master-and-MAIN-loose", `git init -q -b Master . && git commit -q --allow-empty -m c && git branch -q MAIN`, ""},
		{"case-MASTER-only", `git init -q -b MASTER . && git commit -q --allow-empty -m c`, ""},
		{"case-origin-head-Trunk-local-trunk", `git clone -q ../_uptrunk.git . && git branch -q main origin/main && git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/Trunk`, "main"},
		{"local-branch-named-refs-heads-main", `git init -q -b dev . && git commit -q --allow-empty -m c && git branch -q refs/heads/main`, ""},
		{"store-unborn-head", `git init -q --bare . && git remote add upstream ../_upother.git && git fetch -q upstream '+refs/heads/*:refs/heads/*'`, ""},
		{"store-with-main", `git init -q --bare . && git remote add upstream ../_upmain.git && git fetch -q upstream '+refs/heads/*:refs/heads/*'`, "main"},
		{"slash-name", `git clone -q ../_upslash.git . && git branch -q main origin/main`, "release/1.x"},
		{"local-branch-named-origin-trunk", `git clone -q ../_uptrunk.git . && git branch -q main origin/main && git branch -q origin/trunk`, "main"},
		{"origin-head-plain-hash", `git clone -q ../_uptrunk.git . && git branch -q main origin/main && git symbolic-ref -d refs/remotes/origin/HEAD && git update-ref refs/remotes/origin/HEAD $(git rev-parse HEAD)`, "main"},
		{"origin-head-names-refs-heads-trunk", `git clone -q ../_uptrunk.git . && git branch -q main origin/main && git symbolic-ref refs/remotes/origin/HEAD refs/heads/trunk`, "trunk"},
		{"origin-head-trunk-local-trunk-and-main", `git clone -q ../_uptrunk.git . && git branch -q main origin/main`, "trunk"},
		{"tag-main-no-branch", `git init -q -b dev . && git commit -q --allow-empty -m c && git tag main`, ""},
		{"not-a-repository", `true`, ""},
		{"only-a-content-branch", `git init -q -b gitmsg/social . && git commit -q --allow-empty -m c`, ""},
	} {
		dir := defaultBranchFixture(t, root, c.name, c.script)
		if got, _ := DefaultBranch(dir); got != c.want {
			t.Errorf("%s: DefaultBranch() = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestDefaultBranch_knownSteps: the rule gives the origin HEAD target when the names hold it, then main, then master, else no branch, and never a guess.
func TestDefaultBranch_knownSteps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		names      []string
		originHead string
		want       string
	}{
		{nil, "", ""},
		{[]string{"main"}, "", "main"},
		{[]string{"master"}, "", "master"},
		{[]string{"master", "main"}, "", "main"},
		{[]string{"main", "trunk"}, "trunk", "trunk"},
		{[]string{"main"}, "trunk", "main"},
		{[]string{"main", "master"}, "master", "master"},
		{[]string{"alpha", "beta"}, "", ""},
		{[]string{"alpha", "beta"}, "gamma", ""},
		{[]string{"gitmsg/social", "main"}, "gitmsg/social", "gitmsg/social"},
		{[]string{"main", "release/1.x"}, "release/1.x", "release/1.x"},
		{[]string{"Main", "MAIN", "Master"}, "", ""},
		{[]string{"", "main"}, "", "main"},
	}
	for _, c := range cases {
		if got := KnownDefaultBranch(c.names, c.originHead); got != c.want {
			t.Errorf("KnownDefaultBranch(%q, %q) = %q, want %q", c.names, c.originHead, got, c.want)
		}
	}
}
