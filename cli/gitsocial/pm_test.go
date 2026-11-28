// pm_test.go - Tests for the canceled state in the pm commands: the members of milestone show and sprint show, the issue detail and the list icons
package main

import (
	"encoding/json"
	"strings"
	"testing"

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

// TestPrintLines_canceledIcon checks that a milestone row and a sprint row show the canceled icon for each spelling of the state.
func TestPrintLines_canceledIcon(t *testing.T) {
	for _, state := range []string{"canceled", "cancel" + "led"} {
		var out strings.Builder
		printMilestoneLine(&out, pm.Milestone{ID: "#commit:aaaaaaaaaaaa", Title: "v1", State: pm.State(state)})
		printSprintLine(&out, pm.Sprint{ID: "#commit:bbbbbbbbbbbb", Title: "Sprint 1", State: pm.SprintState(state)})
		if got := out.String(); !strings.HasPrefix(got, "◈ ") || !strings.Contains(got, "\n□ ") {
			t.Errorf("rows in state %s = %q, want the canceled icons", state, got)
		}
	}
}
