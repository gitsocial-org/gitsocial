// unpushed_test.go - The unpushed mark in the JSON of an issue, a milestone, a sprint, a release and a pull request
package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// unpushedMarks gives each value of the key IsUnpushed in a JSON document, at any depth.
func unpushedMarks(value any) []bool {
	var marks []bool
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			marks = append(marks, unpushedMarks(item)...)
		}
	case map[string]any:
		for key, item := range v {
			if mark, ok := item.(bool); ok && key == "IsUnpushed" {
				marks = append(marks, mark)
			}
			marks = append(marks, unpushedMarks(item)...)
		}
	}
	return marks
}

// TestCLI_unpushedMarkInJSON: the JSON of each list and each show of pm, release and review, and of show, has IsUnpushed true for the items that origin does not have, and false after a push of their branches.
func TestCLI_unpushedMarkInJSON(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	mustRunCLI(t, dir, cacheDir, "release", "create", "Flag release", "--tag", "v1.0.0", "--version", "1.0.0")
	origin := strings.TrimSpace(gitOutput(t, dir, "remote", "get-url", "origin"))
	rows := [][]string{
		{"pm", "issue", "list"}, {"pm", "issue", "list", "--repo", origin}, {"pm", "issue", "show", ids["issue"]},
		{"pm", "milestone", "list"}, {"pm", "milestone", "show", ids["milestone"]},
		{"pm", "sprint", "list"}, {"pm", "sprint", "show", ids["sprint"]},
		{"pm", "board"},
		{"release", "list"}, {"release", "show", "1.0.0"},
		{"review", "pr", "list"}, {"review", "pr", "show", ids["pr"]},
		{"show", ids["issue"]}, {"show", ids["milestone"]}, {"show", ids["sprint"]}, {"show", ids["pr"]},
	}
	check := func(want bool) {
		t.Helper()
		for _, args := range rows {
			stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
			var document any
			if code != ExitSuccess || json.Unmarshal([]byte(stdout), &document) != nil {
				t.Fatalf("%v: exit %d, want 0 and one JSON document\nstdout: %s\nstderr: %s", args, code, stdout, stderr)
			}
			marks := unpushedMarks(document)
			if len(marks) == 0 {
				t.Errorf("%v: the JSON has no key IsUnpushed: %s", args, stdout)
			}
			for _, mark := range marks {
				if mark != want {
					t.Errorf("%v: IsUnpushed = %v, want %v for each item", args, mark, want)
					break
				}
			}
		}
	}
	check(true)
	runGit(t, dir, "push", "-q", "origin", "gitmsg/pm", "gitmsg/release", "gitmsg/review")
	check(false)
}
