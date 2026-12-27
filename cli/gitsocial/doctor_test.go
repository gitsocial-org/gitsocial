// doctor_test.go - The doctor command: its lines, its JSON document and its exit code
package main

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/client"
)

// doctorRepo makes a repository with one commit, an origin and no problem.
func doctorRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return initCLITestRepo(t)
}

// TestDoctorCmd_exitCode: doctor is exit code 0 with no error and exit code 1 with one, prints its report on stdout and nothing on stderr, and gives the same report as one JSON document with --json.
func TestDoctorCmd_exitCode(t *testing.T) {
	dir, cacheDir := doctorRepo(t), t.TempDir()
	check := func(label string, wantCode int, wantLast string, wantStatuses ...string) {
		t.Helper()
		out, errOut, code := runInProcess(t, dir, cacheDir, "doctor")
		if code != wantCode || errOut != "" || !strings.HasSuffix(out, "\n"+wantLast+"\n") {
			t.Errorf("%s: doctor exit %d, want %d and the last line %q\nstdout: %s\nstderr: %s", label, code, wantCode, wantLast, out, errOut)
		}
		jsonOut, errOut, code := runInProcess(t, dir, cacheDir, "--json", "doctor")
		var report struct{ Checks []client.DoctorCheck }
		decodeCLIJSON(t, jsonOut, &report)
		statuses := map[string]bool{}
		for _, c := range report.Checks {
			statuses[c.Status] = true
			want := c.Check + ": " + c.Result
			if c.Check == "cache" { // the size can grow between two runs
				want = c.Check + ": " + cacheDir
			} else if c.Subject != "" {
				want = c.Check + ": " + c.Subject + ": " + c.Result
			}
			if !strings.Contains(out, want) {
				t.Errorf("%s: the text output has no %q\n%s", label, want, out)
			}
		}
		if code != wantCode || errOut != "" || jsonDocuments(t, jsonOut) != 1 || len(statuses) != len(wantStatuses) {
			t.Errorf("%s: --json doctor exit %d, want %d and one document\nstdout: %s\nstderr: %s", label, code, wantCode, jsonOut, errOut)
		}
		for _, status := range wantStatuses {
			if !statuses[status] {
				t.Errorf("%s: --json doctor has no entry with the status %s\n%s", label, status, jsonOut)
			}
		}
	}
	check("no problem", ExitSuccess, "No problems found", client.DoctorOK)
	runGit(t, dir, "config", "gitsocial.pushRemote", "gone")
	check("a warning", ExitSuccess, "0 errors, 1 warning", client.DoctorOK, client.DoctorWarning)
	runGit(t, dir, "config", "--unset", "gitsocial.pushRemote")
	mustRunCLI(t, dir, cacheDir, "pm", "init")
	damageConfig(t, dir, "pm")
	check("an error", ExitError, "1 error, 0 warnings", client.DoctorOK, client.DoctorError)
}

// TestPrintDoctor_lines: an entry is one line with its mark, its check, its subject when it has one and its result, a repair is a line below it, and the last line counts the problems.
func TestPrintDoctor_lines(t *testing.T) {
	ok := client.DoctorCheck{Check: "a", Status: client.DoctorOK, Result: "fine"}
	warning := client.DoctorCheck{Check: "b", Subject: "s", Status: client.DoctorWarning, Result: "odd", Repair: "do this"}
	failure := client.DoctorCheck{Check: "c", Status: client.DoctorError, Result: "bad"}
	for _, tc := range []struct {
		checks []client.DoctorCheck
		want   string
	}{
		{[]client.DoctorCheck{ok}, "✓ a: fine\nNo problems found\n"},
		{[]client.DoctorCheck{ok, warning, failure}, "✓ a: fine\n! b: s: odd\n    repair: do this\n✗ c: bad\n1 error, 1 warning\n"},
		{[]client.DoctorCheck{failure, failure}, "✗ c: bad\n✗ c: bad\n2 errors, 0 warnings\n"},
		{[]client.DoctorCheck{warning, warning}, "! b: s: odd\n    repair: do this\n! b: s: odd\n    repair: do this\n0 errors, 2 warnings\n"},
	} {
		var out strings.Builder
		printDoctor(&out, tc.checks)
		if out.String() != tc.want {
			t.Errorf("printDoctor(%+v) = %q\nwant %q", tc.checks, out.String(), tc.want)
		}
	}
}
