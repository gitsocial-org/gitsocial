// pm_test.go - Tests for the canceled state in the pm commands: the members of milestone show and sprint show, the issue detail, the list icons and the reference of a list row
package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// pmCreatedID runs a create command with --json and returns the ID it prints.
func pmCreatedID(t *testing.T, dir, cacheDir string, args ...string) string {
	t.Helper()
	stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json", "pm"}, args...)...)
	if code != 0 {
		t.Fatalf("pm %v: exit %d\n%s%s", args, code, stdout, stderr)
	}
	var created struct{ ID string }
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || created.ID == "" {
		t.Fatalf("pm %v --json output has no ID: %v\n%s", args, err, stdout)
	}
	return created.ID
}

// TestPMShow_listsCanceledMember checks that milestone show and sprint show list a canceled member, and that the issue detail shows the canceled state.
func TestPMShow_listsCanceledMember(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "init", "--framework", "scrum"); code != 0 {
		t.Fatalf("pm init: exit %d\n%s", code, stderr)
	}
	milestone := pmCreatedID(t, dir, cacheDir, "milestone", "create", "v1")
	sprint := pmCreatedID(t, dir, cacheDir, "sprint", "create", "Sprint 1", "--start", "2026-01-01", "--end", "2026-01-14")
	issue := pmCreatedID(t, dir, cacheDir, "issue", "create", "Dropped work", "--milestone", milestone, "--sprint", sprint)
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "issue", "edit", issue, "--state", "canceled"); code != 0 {
		t.Fatalf("issue edit --state canceled: exit %d\n%s", code, stderr)
	}
	for _, args := range [][]string{{"milestone", "show", milestone}, {"sprint", "show", sprint}} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"pm"}, args...)...)
		if code != 0 {
			t.Fatalf("pm %v: exit %d\n%s", args, code, stderr)
		}
		if !strings.Contains(stdout, "Dropped work") {
			t.Errorf("pm %v does not list the canceled member:\n%s", args, stdout)
		}
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "pm", "issue", "show", issue)
	if code != 0 {
		t.Fatalf("issue show: exit %d\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "State: canceled\n") {
		t.Errorf("issue show does not show the canceled state:\n%s", stdout)
	}
}

// TestPrintLines_canceledIcon checks that a milestone row and a sprint row show the canceled icon for each spelling of the state, and the full reference of the item.
func TestPrintLines_canceledIcon(t *testing.T) {
	const milestoneID, sprintID = "https://example.test/o/r#commit:aaaaaaaaaaaa@gitmsg/pm", "https://example.test/o/r#commit:bbbbbbbbbbbb@gitmsg/pm"
	for _, state := range []string{"canceled", "cancel" + "led"} {
		var out strings.Builder
		printMilestoneLine(&out, pm.Milestone{ItemHead: resolve.ItemHead{ID: milestoneID, Subject: "v1"}, State: pm.State(state)})
		printSprintLine(&out, pm.Sprint{ItemHead: resolve.ItemHead{ID: sprintID, Subject: "Sprint 1"}, State: pm.SprintState(state)})
		if got := out.String(); !strings.HasPrefix(got, "◈ "+milestoneID+" v1") || !strings.Contains(got, "\n□ "+sprintID+" Sprint 1") {
			t.Errorf("rows in state %s = %q, want the canceled icons and the full references", state, got)
		}
	}
}

// TestPMListLines_referenceForShow checks that the reference in a row of milestone list and of sprint list is one that milestone show and sprint show accept.
func TestPMListLines_referenceForShow(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "init", "--framework", "scrum"); code != 0 {
		t.Fatalf("pm init: exit %d\n%s", code, stderr)
	}
	pmCreatedID(t, dir, cacheDir, "milestone", "create", "v1")
	pmCreatedID(t, dir, cacheDir, "sprint", "create", "Sprint 1", "--start", "2026-01-01", "--end", "2026-01-14")
	for _, kind := range []string{"milestone", "sprint"} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, "pm", kind, "list")
		fields := strings.Fields(stdout)
		if code != 0 || len(fields) < 2 {
			t.Fatalf("pm %s list: exit %d\n%s%s", kind, code, stdout, stderr)
		}
		shown, stderr, code := runInProcess(t, dir, cacheDir, "pm", kind, "show", fields[1])
		if code != 0 || !strings.Contains(shown, fields[1]) {
			t.Errorf("pm %s show %s: exit %d\n%s%s\nwant the item of the list row", kind, fields[1], code, shown, stderr)
		}
	}
}

// TestShow_milestoneAndSprintAsTheirType checks that show of a milestone and of a sprint prints what milestone show and sprint show print, as text and as JSON.
func TestShow_milestoneAndSprintAsTheirType(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "init", "--framework", "scrum"); code != 0 {
		t.Fatalf("pm init: exit %d\n%s", code, stderr)
	}
	milestone := pmCreatedID(t, dir, cacheDir, "milestone", "create", "v1", "--due", "2026-02-01")
	sprint := pmCreatedID(t, dir, cacheDir, "sprint", "create", "Sprint 1", "--start", "2026-01-01", "--end", "2026-01-14")
	pmCreatedID(t, dir, cacheDir, "issue", "create", "Planned work", "--milestone", milestone, "--sprint", sprint)
	for _, tc := range []struct{ kind, id string }{{"milestone", milestone}, {"sprint", sprint}} {
		for _, json := range [][]string{nil, {"--json"}} {
			want, stderr, code := runInProcess(t, dir, cacheDir, append(json, "pm", tc.kind, "show", tc.id)...)
			if code != 0 {
				t.Fatalf("pm %s show: exit %d\n%s", tc.kind, code, stderr)
			}
			got, stderr, code := runInProcess(t, dir, cacheDir, append(json, "show", tc.id)...)
			if code != 0 {
				t.Fatalf("show %s: exit %d\n%s", tc.kind, code, stderr)
			}
			if got != want {
				t.Errorf("show of a %s %v =\n%s\nwant the output of pm %s show:\n%s", tc.kind, json, got, tc.kind, want)
			}
		}
	}
}

// TestPMSprintList_sprintWithNoState lists a sprint whose message has no state in pm sprint list and with --state all, as resolve.IsOpen reads it.
func TestPMSprintList_sprintWithNoState(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "init", "--framework", "scrum"); code != 0 {
		t.Fatalf("pm init: exit %d\n%s", code, stderr)
	}
	if _, err := git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: pm.PMBranch, Message: "Stateless sprint\n\nGitMsg: ext=\"pm\"; type=\"sprint\"; start=\"2026-02-01\"; end=\"2026-02-14\"; v=\"0.1.0\"", Signing: git.Unsigned}); err != nil {
		t.Fatalf("CreateCommitOnBranch() error = %v", err)
	}
	for _, args := range [][]string{{"pm", "sprint", "list"}, {"pm", "sprint", "list", "--state", "all"}} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || !strings.Contains(stdout, "Stateless sprint") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want the sprint with no state", args, code, stdout, stderr)
		}
	}
}
