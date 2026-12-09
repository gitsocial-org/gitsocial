// flag_values_test.go - The value of an enum flag and of a date flag
package main

import (
	"encoding/json"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// flagFixture is a repository with a local bare origin, an issue, a milestone, a sprint, a pull request and its feedback, and the hash of each.
func flagFixture(t *testing.T) (string, string, map[string]string) {
	t.Helper()
	dir, cacheDir, origin := destructiveRepo(t), t.TempDir(), t.TempDir()
	runGit(t, origin, "init", "-q", "--bare")
	runGit(t, dir, "remote", "set-url", "origin", origin)
	runGit(t, dir, "push", "-q", "origin", "main", "feature-merge")
	for _, ext := range []string{"pm", "review"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	hash := func(args ...string) string { return protocol.RefHash(createdID(t, dir, cacheDir, args...)) }
	ids := map[string]string{
		"issue":     hash("pm", "issue", "create", "Flag issue"),
		"milestone": hash("pm", "milestone", "create", "Flag milestone"),
		"sprint":    hash("pm", "sprint", "create", "Flag sprint", "--start", "2026-01-01", "--end", "2026-01-14"),
		"pr":        hash("review", "pr", "create", "Flag PR", "--base", "main", "--head", "feature-merge"),
		"memo":      hash("memo", "create", "Flag memo", "--scope", "project", "--body", "x"),
	}
	ids["feedback"] = hash("review", "feedback", "approve", ids["pr"], "-m", "LGTM")
	return dir, cacheDir, ids
}

// refsOf lists each ref of the repository with its object.
func refsOf(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "for-each-ref", "--format=%(refname) %(objectname)").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// enumFlagRow is a command line with a value outside the set of one flag, the set that the error names, and whether the help of the flag names it.
type enumFlagRow struct {
	args       []string
	flag, set  string
	help       bool
	subcommand string
}

// enumFlagRows gives the rows of TestCLI_enumFlagValues, with the hashes of the fixture.
func enumFlagRows(ids map[string]string) []enumFlagRow {
	fixed := []enumFlagRow{
		{[]string{"pm", "issue", "list", "--state", "opne"}, "state", "open, closed, canceled or all", true, "pm issue list"},
		{[]string{"pm", "issue", "list", "--state", "cancelxyz"}, "state", "open, closed, canceled or all", true, "pm issue list"},
		{[]string{"pm", "milestone", "list", "--state", "opne"}, "state", "open, closed, canceled or all", true, "pm milestone list"},
		{[]string{"pm", "sprint", "list", "--state", "opne"}, "state", "planned, active, completed, canceled or all", true, "pm sprint list"},
		{[]string{"pm", "issue", "list", "--sort", "bogus"}, "sort", "created, due, priority or updated", true, "pm issue list"},
		{[]string{"pm", "issue", "list", "--sort", "due:up"}, "sort", "asc or desc", true, "pm issue list"},
		{[]string{"pm", "issue", "edit", ids["issue"], "--state", "bogus"}, "state", "open, closed or canceled", true, "pm issue edit"},
		{[]string{"pm", "issue", "edit", ids["issue"], "--state", ""}, "state", "open, closed or canceled", true, "pm issue edit"},
		{[]string{"pm", "milestone", "edit", ids["milestone"], "--state", "bogus"}, "state", "open, closed or canceled", true, "pm milestone edit"},
		{[]string{"pm", "milestone", "edit", ids["milestone"], "--state", ""}, "state", "open, closed or canceled", true, "pm milestone edit"},
		{[]string{"pm", "sprint", "edit", ids["sprint"], "--state", "bogus"}, "state", "planned, active, completed or canceled", true, "pm sprint edit"},
		{[]string{"pm", "sprint", "edit", ids["sprint"], "--state", ""}, "state", "planned, active, completed or canceled", true, "pm sprint edit"},
		{[]string{"pm", "init", "--framework", "waterfall"}, "framework", "minimal, kanban or scrum", true, "pm init"},
		{[]string{"review", "pr", "list", "--state", "opne"}, "state", "open, merged, closed or all", true, "review pr list"},
		{[]string{"review", "pr", "list", "--state", "open,mreged"}, "state", "open, merged, closed or all", true, "review pr list"},
		{[]string{"review", "pr", "merge", ids["pr"], "--strategy", "bogus"}, "strategy", "ff, squash, rebase or merge", true, "review pr merge"},
		{[]string{"review", "pr", "sync", ids["pr"], "--strategy", "bogus"}, "strategy", "rebase or merge", true, "review pr sync"},
		{[]string{"review", "feedback", "edit", ids["feedback"], "--state", "bogus"}, "state", "approved or changes-requested", true, "review feedback edit"},
		{[]string{"search", "x", "--state", "opne"}, "state", "open, closed, merged, canceled, planned, active, completed or all", true, "search"},
		{[]string{"search", "x", "--sort", "bogus"}, "sort", "score or date", true, "search"},
		{[]string{"search", "x", "--group-by", "bogus"}, "group-by", "state, author, type, extension, repo, label, assignee, reviewer, milestone or base", true, "search"},
		{[]string{"search", "x", "--type", "memo", "--tier", "bogus"}, "tier", "session, personal, project or inherited", true, "search"},
		{[]string{"search", "x", "--type", "memo", "--tier", "external"}, "tier", "session, personal, project or inherited", true, "search"},
		{[]string{"search", "x", "--type", "bogus"}, "type", "post, comment, repost, quote, pr, pull-request, pullrequest, issue, milestone, sprint, release, feedback, review or memo", false, "search"},
		{[]string{"log", "--type", "post,bogus"}, "type", "post, comment, repost, quote, list-create, list-delete, config or metadata", true, "log"},
		{[]string{"memo", "list", "--tier", "bogus"}, "tier", "session, personal, project, inherited or external", true, "memo list"},
		{[]string{"memo", "create", "M", "--scope", "bogus"}, "scope", "session, personal or project", true, "memo create"},
		{[]string{"memo", "promote", ids["memo"], "--to", "bogus"}, "to", "personal or project", true, "memo promote"},
	}
	subs := []string{"", "all", "pm", "release", "review", "social"}
	rows := make([]enumFlagRow, 0, len(fixed)+3*len(subs))
	rows = append(rows, fixed...)
	for _, sub := range subs {
		path := strings.TrimSpace("import " + sub)
		args := strings.Fields(path)
		rows = append(rows,
			enumFlagRow{append(slices.Clone(args), "--labels", "bogus"), "labels", "auto, raw or skip", true, path},
			enumFlagRow{append(slices.Clone(args), "--state", "bogus"), "state", "open, closed, merged or all", true, path},
			enumFlagRow{append(slices.Clone(args), "--host", "bogus"), "host", "github, gitlab, gitea or bitbucket", true, path},
		)
	}
	return rows
}

// TestCLI_enumFlagValues: a value outside the set of an enum flag is exit 2 with only the one error line that names the flag and the set, also as JSON with --json, writes nothing, and the help of the flag or of its command names the same set.
func TestCLI_enumFlagValues(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	tree := walkCommands(buildRootCmd())
	for _, row := range enumFlagRows(ids) {
		value := row.args[len(row.args)-1]
		if row.flag == "sort" && strings.Contains(value, ":") {
			_, value, _ = strings.Cut(value, ":")
		} else if strings.Contains(value, ",") {
			_, value, _ = strings.Cut(value, ",")
		}
		want := "invalid --" + row.flag + " \"" + value + "\": use " + row.set
		before := refsOf(t, dir)
		stdout, stderr, code := runInProcess(t, dir, cacheDir, row.args...)
		if code != ExitInvalidArgs || stdout != "" || stderr != "error: "+want+"\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want exit %d and %q", row.args, code, stdout, stderr, ExitInvalidArgs, want)
		}
		if after := refsOf(t, dir); after != before {
			t.Errorf("%v: the refs changed\nbefore %s\nafter %s", row.args, before, after)
		}
		stdout, _, code = runInProcess(t, dir, cacheDir, append([]string{"--json"}, row.args...)...)
		var got map[string]string
		if err := json.Unmarshal([]byte(stdout), &got); code != ExitInvalidArgs || err != nil || got["error"] != want {
			t.Errorf("--json %v: exit %d, stdout %q, want exit %d and the JSON error %q", row.args, code, stdout, ExitInvalidArgs, want)
		}
		if !row.help {
			continue
		}
		cmd := tree[row.subcommand]
		usage := cmd.Flags().Lookup(row.flag).Usage
		if set := helpSets(row.set)[0]; !slices.Contains(helpSets(usage), set) && !slices.Contains(helpSets(cmd.Long), set) {
			t.Errorf("%s --%s: the help of the flag and of the command name another set than %q", row.subcommand, row.flag, row.set)
		}
	}
}

// setRun is a run of two or more lowercase values joined by a comma or "or".
var setRun = regexp.MustCompile(`\b[a-z][a-z-]*(?:(?:, |,? or )[a-z][a-z-]*)+`)

// helpSets reads each run of values in a text, with no colon and one space for each run of spaces, as one comma-separated text.
func helpSets(text string) []string {
	runs := setRun.FindAllString(strings.Join(strings.Fields(strings.ReplaceAll(text, ":", "")), " "), -1)
	sets := make([]string, 0, len(runs))
	for _, run := range runs {
		var values []string
		for _, field := range strings.FieldsFunc(run, func(r rune) bool { return r == ',' || r == ' ' }) {
			if field != "or" {
				values = append(values, field)
			}
		}
		sets = append(sets, strings.Join(values, ","))
	}
	return sets
}

// setHelp is a help text that names a set of values after a colon or a comma.
var setHelp = regexp.MustCompile(`(?:: |, )[a-z][a-z-]*(?:(?:, |,? or )[a-z][a-z-]*)+(?:$|;|, )`)

// TestCLI_enumFlagRowsCoverEachSetFlag: each string flag whose help names a set of values has a row in TestCLI_enumFlagValues.
func TestCLI_enumFlagRowsCoverEachSetFlag(t *testing.T) {
	notASet := []string{"search --repo", "social timeline --repo"}
	covered := map[string]bool{}
	for _, row := range enumFlagRows(map[string]string{}) {
		covered[row.subcommand+" --"+row.flag] = true
	}
	for path, cmd := range walkCommands(buildRootCmd()) {
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			key := path + " --" + f.Name
			if f.Value.Type() == "string" && setHelp.MatchString(f.Usage) && !covered[key] && !slices.Contains(notASet, key) {
				t.Errorf("%s help %q names a set, and TestCLI_enumFlagValues has no row for it", key, f.Usage)
			}
		})
	}
}

// TestCLI_enumFlagGoodValues: a value of the set of each enum flag, all for each state filter, and a date of each date flag pass.
func TestCLI_enumFlagGoodValues(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	for _, args := range [][]string{
		{"pm", "issue", "list", "--state", "canceled"},
		{"pm", "issue", "list", "--state", "all", "--sort", "due:asc"},
		{"pm", "issue", "list", "--sort", "priority"},
		{"pm", "milestone", "list", "--state", "all"},
		{"pm", "sprint", "list", "--state", "completed"},
		{"pm", "sprint", "list", "--state", "all"},
		{"review", "pr", "list", "--state", "open,merged"},
		{"review", "pr", "list", "--state", "all"},
		{"search", "x", "--state", "active", "--sort", "date", "--group-by", "state"},
		{"search", "x", "--state", "all"},
		{"search", "x", "--type", "memo", "--tier", "project"},
		{"search", "x", "--type", "Pull-Request"},
		{"search", "x", "--after", "2026-01-01", "--before", "2030-01-01"},
		{"log", "--after", "2026-01-01", "--before", "2030-01-01"},
		{"log", "--type", "post, list-create"},
		{"memo", "list", "--tier", "project"},
		{"memo", "create", "Scoped", "--scope", "project", "--body", "x"},
		{"pm", "issue", "create", "Due", "--due", "2026-03-01"},
		{"pm", "issue", "edit", ids["issue"], "--state", "closed", "--due", "2026-03-02"},
		{"pm", "milestone", "create", "Due", "--due", "2026-03-01"},
		{"pm", "milestone", "edit", ids["milestone"], "--state", "canceled", "--due", "2026-03-02"},
		{"pm", "sprint", "edit", ids["sprint"], "--state", "active", "--start", "2026-02-01", "--end", "2026-02-14"},
		{"review", "feedback", "edit", ids["feedback"], "--state", "changes-requested"},
		{"pm", "init", "--framework", "scrum"},
	} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, args...); code != ExitSuccess {
			t.Errorf("%v: exit %d, want 0\n%s%s", args, code, stdout, stderr)
		}
	}
}

// TestCLI_enumFlagEmptyValue: an explicit empty value of a flag is the flag not given, so the command prints what it prints with the reference flags; a row with no reference is not refused by the check.
func TestCLI_enumFlagEmptyValue(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "Second issue", "--due", "2026-03-01")
	for _, row := range []struct{ args, reference []string }{
		{[]string{"pm", "issue", "list", "--state", ""}, []string{"pm", "issue", "list"}},
		{[]string{"pm", "issue", "list", "--sort", ""}, []string{"pm", "issue", "list"}},
		{[]string{"pm", "issue", "list", "--sort", "created:"}, []string{"pm", "issue", "list", "--sort", "created"}},
		{[]string{"pm", "issue", "list", "--sort", ":asc"}, []string{"pm", "issue", "list", "--sort", "created:asc"}},
		{[]string{"pm", "milestone", "list", "--state", ""}, []string{"pm", "milestone", "list"}},
		{[]string{"pm", "sprint", "list", "--state", ""}, []string{"pm", "sprint", "list"}},
		{[]string{"review", "pr", "list", "--state", ""}, []string{"review", "pr", "list", "--state", "all"}},
		{[]string{"search", "issue", "--state", "", "--sort", "", "--group-by", ""}, []string{"search", "issue"}},
		{[]string{"search", "x", "--type", ""}, []string{"search", "x"}},
		{[]string{"log", "--type", ""}, []string{"log"}},
		{[]string{"memo", "list", "--tier", ""}, []string{"memo", "list"}},
		{[]string{"--json", "memo", "create", "Empty scope", "--scope", "", "--body", "x"}, nil},
		{[]string{"pm", "init", "--framework", ""}, nil},
		{[]string{"review", "pr", "merge", ids["pr"], "--strategy", ""}, nil},
		{[]string{"import", "--labels", "", "--state", "", "--host", ""}, nil},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, row.args...)
		if code == ExitInvalidArgs || strings.Contains(stdout+stderr, "invalid --") {
			t.Errorf("%v: exit %d, the empty value is refused\n%s%s", row.args, code, stdout, stderr)
			continue
		}
		if row.reference == nil {
			continue
		}
		want, _, _ := runInProcess(t, dir, cacheDir, row.reference...)
		stdout, want = searchTime.ReplaceAllString(stdout, ""), searchTime.ReplaceAllString(want, "")
		if code != ExitSuccess || stdout != want {
			t.Errorf("%v: exit %d, stdout\n%s\nwant the stdout of %v\n%s", row.args, code, stdout, row.reference, want)
		}
	}
}

// britishCanceled is the British spelling of the state canceled.
const britishCanceled = "cancel" + "led"

// searchTime is the time of a search in its count line, which differs from run to run.
var searchTime = regexp.MustCompile(`\(\d+(\.\d+)?ms\)`)

// TestCLI_cancelledSpelling: the British spelling of a state flag is canceled, so an edit writes canceled and a filter lists what canceled lists.
func TestCLI_cancelledSpelling(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	for _, kind := range []string{"issue", "milestone", "sprint"} {
		mustRunCLI(t, dir, cacheDir, "pm", kind, "edit", ids[kind], "--state", britishCanceled)
		var shown struct{ State string }
		if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "pm", kind, "show", ids[kind])), &shown); err != nil || shown.State != "canceled" {
			t.Errorf("pm %s edit --state %s: the state is %q, want canceled (%v)", kind, britishCanceled, shown.State, err)
		}
	}
	for _, args := range [][]string{
		{"pm", "issue", "list", "--state"},
		{"pm", "milestone", "list", "--state"},
		{"pm", "sprint", "list", "--state"},
		{"search", "Flag", "--state"},
	} {
		got, stderr, code := runInProcess(t, dir, cacheDir, append(slices.Clone(args), britishCanceled)...)
		want := mustRunCLI(t, dir, cacheDir, append(slices.Clone(args), "canceled")...)
		got, want = searchTime.ReplaceAllString(got, ""), searchTime.ReplaceAllString(want, "")
		if code != ExitSuccess || got != want || !strings.Contains(want, "Flag") {
			t.Errorf("%v %s: exit %d, stdout\n%s%s\nwant the stdout of canceled\n%s", args, britishCanceled, code, got, stderr, want)
		}
	}
}

// TestCLI_dateFlagValues: a date flag takes YYYY-MM-DD; another value is exit 2 with the one error line that names the flag and the form, and writes nothing.
func TestCLI_dateFlagValues(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	for _, row := range []struct {
		args []string
		flag string
	}{
		{[]string{"pm", "issue", "create", "D", "--due", "2026-13-40"}, "due"},
		{[]string{"pm", "issue", "edit", ids["issue"], "--due", "tomorrow"}, "due"},
		{[]string{"pm", "milestone", "create", "D", "--due", "2026/01/01"}, "due"},
		{[]string{"pm", "milestone", "edit", ids["milestone"], "--due", "x"}, "due"},
		{[]string{"pm", "sprint", "create", "D", "--start", "x", "--end", "2026-01-02"}, "start"},
		{[]string{"pm", "sprint", "create", "D", "--start", "2026-01-01", "--end", "x"}, "end"},
		{[]string{"pm", "sprint", "edit", ids["sprint"], "--start", "x"}, "start"},
		{[]string{"pm", "sprint", "edit", ids["sprint"], "--end", "x"}, "end"},
		{[]string{"log", "--after", "x"}, "after"},
		{[]string{"log", "--before", "x"}, "before"},
		{[]string{"search", "q", "--after", "x"}, "after"},
		{[]string{"search", "q", "--before", "x"}, "before"},
		{[]string{"import", "--since", "x"}, "since"},
	} {
		value := ""
		for i, arg := range row.args {
			if arg == "--"+row.flag {
				value = row.args[i+1]
			}
		}
		want := "error: invalid --" + row.flag + " \"" + value + "\": use YYYY-MM-DD\n"
		before := refsOf(t, dir)
		stdout, stderr, code := runInProcess(t, dir, cacheDir, row.args...)
		if code != ExitInvalidArgs || stdout != "" || !strings.HasSuffix(stderr, want) || strings.Contains(stderr, "Usage:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want exit %d and %q", row.args, code, stdout, stderr, ExitInvalidArgs, want)
		}
		if after := refsOf(t, dir); after != before {
			t.Errorf("%v: the refs changed", row.args)
		}
	}
}
