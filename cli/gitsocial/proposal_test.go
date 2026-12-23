// proposal_test.go - Tests of proposal accept and proposal decline against the library path of the TUI
package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuiproposal"
)

// proposalLine is the line of gitsocial history that names a proposal by its reference.
var proposalLine = regexp.MustCompile(`(?m)^Proposal - (\S+) - `)

// closeProposal closes the issue from the repository of the proposer.
func closeProposal(t *testing.T, proposer, cacheDir, issue string) {
	t.Helper()
	mustRunCLI(t, proposer, cacheDir, "pm", "issue", "close", issue)
}

// proposalWorkspace returns an owner repository with an issue, a cache that holds the proposal that propose writes in another repository, the issue and the reference of the proposal that history prints.
func proposalWorkspace(t *testing.T, propose func(t *testing.T, proposer, cacheDir, issue string)) (dir, cacheDir, issue, proposal string) {
	t.Helper()
	dir, cacheDir = initCLITestRepo(t), t.TempDir()
	proposer := initCLITestRepo(t)
	runGit(t, proposer, "remote", "set-url", "origin", "https://github.com/test/cli-proposer.git")
	runGit(t, proposer, "config", "user.email", "proposer@test.com")
	runGit(t, proposer, "config", "user.name", "Proposer")
	issue = createdID(t, dir, cacheDir, "pm", "issue", "create", "Crash on start")
	propose(t, proposer, cacheDir, issue)
	match := proposalLine.FindStringSubmatch(mustRunCLI(t, dir, cacheDir, "history", issue))
	if match == nil {
		t.Fatalf("history %s: no proposal line", issue)
	}
	return dir, cacheDir, issue, match[1]
}

// hashOrTime matches a hash and a time of a message, the parts that differ between two fixtures.
var hashOrTime = regexp.MustCompile(`[0-9a-f]{12,40}|\d{4}-\d{2}-\d{2}T[0-9:]+(Z|[+-][0-9:]+)?`)

// gitText returns the output of a git command in dir with each hash and time replaced.
func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return hashOrTime.ReplaceAllString(gitOutput(t, dir, args...), "X")
}

// libraryPath runs a proposal action of the TUI on a fixture and fails on an error.
func libraryPath(t *testing.T, dir, cacheDir, proposal string, action func(workdir, ref string) (bool, string, string)) {
	t.Helper()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer cache.Reset()
	if ok, errMsg, _ := action(dir, proposal); !ok {
		t.Fatalf("the TUI path: %s", errMsg)
	}
}

// TestProposalAccept_writesWhatTheTUIWrites checks that proposal accept prints one line and writes the accepting edit that the accept of the TUI writes on a twin fixture.
func TestProposalAccept_writesWhatTheTUIWrites(t *testing.T) {
	dir, cacheDir, issue, proposal := proposalWorkspace(t, closeProposal)
	twin, twinCache, _, twinProposal := proposalWorkspace(t, closeProposal)
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "proposal", "accept", proposal)
	if want := "✓ Proposal accepted: " + issue + "\n"; code != ExitSuccess || stdout != want || stderr != "" {
		t.Fatalf("proposal accept: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	libraryPath(t, twin, twinCache, twinProposal, tuiproposal.Accept)
	got, want := gitText(t, dir, "log", "-1", "--format=%an <%ae>%n%B", "gitmsg/pm"), gitText(t, twin, "log", "-1", "--format=%an <%ae>%n%B", "gitmsg/pm")
	if got != want || !strings.Contains(got, "accepts=") {
		t.Errorf("the accepting edit of the CLI:\n%s\nwant that of the TUI:\n%s", got, want)
	}
	if !strings.Contains(mustRunCLI(t, dir, cacheDir, "pm", "issue", "show", issue), "closed") {
		t.Error("after proposal accept, the issue is not closed")
	}
}

// TestProposalDecline_writesWhatTheTUIWrites checks that proposal decline prints one line and writes the decline ref that the decline of the TUI writes on a twin fixture, and changes no item.
func TestProposalDecline_writesWhatTheTUIWrites(t *testing.T) {
	dir, cacheDir, issue, proposal := proposalWorkspace(t, closeProposal)
	twin, twinCache, _, twinProposal := proposalWorkspace(t, closeProposal)
	before := gitOutput(t, dir, "rev-parse", "gitmsg/pm")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "proposal", "decline", proposal)
	if want := "✓ Proposal declined: " + issue + "\n"; code != ExitSuccess || stdout != want || stderr != "" {
		t.Fatalf("proposal decline: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
	}
	libraryPath(t, twin, twinCache, twinProposal, tuiproposal.Decline)
	refs := []string{"for-each-ref", "--format=%(refname:short) %(contents)", gitmsg.DeclinesRefPrefix}
	got, want := gitText(t, dir, refs...), gitText(t, twin, refs...)
	if got != want || strings.TrimSpace(got) == "" {
		t.Errorf("the decline ref of the CLI %q, want that of the TUI %q", got, want)
	}
	if after := gitOutput(t, dir, "rev-parse", "gitmsg/pm"); after != before {
		t.Errorf("proposal decline moved gitmsg/pm from %s to %s", before, after)
	}
}

// TestProposal_errorOfTheLibrary checks that a reference that is no proposal, a hash with no repository, a second decline, and a second accept or a decline after the accept of a declined proposal give the text of the library with exit code 1, and with --json one error document.
func TestProposal_errorOfTheLibrary(t *testing.T) {
	dir, cacheDir, issue, proposal := proposalWorkspace(t, closeProposal)
	mustRunCLI(t, dir, cacheDir, "proposal", "decline", proposal)
	refuses := func(want string, args ...string) {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitError || stdout != "" || stderr != "error: "+want+"\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want exit 1 and %q", args, code, stdout, stderr, want)
		}
		stdout, stderr, code = runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
		var doc map[string]string
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil || code != ExitError || doc["error"] != want || stderr != "" {
			t.Errorf("--json %v: exit %d, stdout %q, stderr %q, want exit 1 and the error %q", args, code, stdout, stderr, want)
		}
	}
	refuses("ref is not an edit of any canonical", "proposal", "accept", issue)
	refuses("ref is not a cross-repo proposal", "proposal", "decline", issue)
	refuses("proposal ref must be <url>#commit:<hash> with 12 or more lowercase hex characters in the hash", "proposal", "accept", "abcdef123456")
	refuses("this proposal has already been declined", "proposal", "decline", proposal)
	mustRunCLI(t, dir, cacheDir, "proposal", "accept", proposal)
	refuses("this proposal has already been accepted", "proposal", "accept", proposal)
	refuses("this proposal has already been accepted", "proposal", "decline", proposal)
}

// TestProposalAccept_invalidArgumentIsExitCode2 checks that a refusal of the writer with the code INVALID_ARGUMENT, a proposal with an empty subject, gives its text with exit code 2 and writes nothing.
func TestProposalAccept_invalidArgumentIsExitCode2(t *testing.T) {
	emptySubject := func(t *testing.T, proposer, cacheDir, issue string) {
		fields := map[string]string{"type": "issue", "state": "open", "edits": issue}
		message, err := protocol.FormatMessage("", protocol.Header{Ext: "pm", V: "0.1.0", Fields: fields}, nil)
		if err != nil {
			t.Fatalf("format the proposal: %v", err)
		}
		if _, err := git.CreateCommitOnBranch(proposer, git.BranchCommit{Branch: pm.PMBranch, Message: message, Signing: git.Unsigned}); err != nil {
			t.Fatalf("commit the proposal: %v", err)
		}
		mustRunCLI(t, proposer, cacheDir, "history", issue)
	}
	dir, cacheDir, _, proposal := proposalWorkspace(t, emptySubject)
	before := gitOutput(t, dir, "rev-parse", "gitmsg/pm")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "proposal", "accept", proposal)
	if code != ExitInvalidArgs || stdout != "" || stderr != "error: issue subject cannot be empty\n" {
		t.Errorf("proposal accept of an empty subject: exit %d, stdout %q, stderr %q, want exit 2 with the text of the writer", code, stdout, stderr)
	}
	if after := gitOutput(t, dir, "rev-parse", "gitmsg/pm"); after != before {
		t.Errorf("the refused accept moved gitmsg/pm from %s to %s", before, after)
	}
}

// TestProposal_jsonOutcome checks that --json gives one document with the outcome of the library on a success.
func TestProposal_jsonOutcome(t *testing.T) {
	for _, verb := range []string{"accept", "decline"} {
		dir, cacheDir, issue, proposal := proposalWorkspace(t, closeProposal)
		stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "proposal", verb, proposal)
		var out struct{ Ext, CanonicalRef, MirrorHash string }
		if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != ExitSuccess || stderr != "" || jsonDocuments(t, stdout) != 1 {
			t.Fatalf("--json proposal %s: exit %d, stdout %q, stderr %q, want one document", verb, code, stdout, stderr)
		}
		if out.Ext != "pm" || out.CanonicalRef != issue || (verb == "accept") != (out.MirrorHash != "") {
			t.Errorf("--json proposal %s = %+v, want the extension pm, the issue %s, and a mirror only for accept", verb, out, issue)
		}
	}
}

// TestProposal_argumentCount checks that proposal accept and proposal decline with no reference or with two give the usage and exit code 2.
func TestProposal_argumentCount(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, args := range [][]string{{"proposal", "accept"}, {"proposal", "decline", "a", "b"}} {
		_, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitInvalidArgs || !strings.Contains(stderr, "Usage:") || !strings.Contains(stderr, "arg(s)") {
			t.Errorf("%v: exit %d, stderr %q, want exit 2 with the usage", args, code, stderr)
		}
	}
}
