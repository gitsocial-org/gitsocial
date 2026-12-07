// log_chunks_test.go - The log reads its history in chunks: one pass, the result of a full filter, and the error of git
package social

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

const logCommentHeader = "\n\n" + `GitMsg: ext="social"; type="comment"; original="#commit:a7aa00000001"; v="0.1.0"`

// logHistory adds the messages, the oldest first, to the social branch of a new workspace, after the commits of the fixture.
func logHistory(t *testing.T, messages []string) string {
	t.Helper()
	workdir := initWorkspace(t)
	times := make([]time.Time, len(messages))
	start := time.Now().Add(-time.Hour)
	for i := range times {
		times[i] = start.Add(time.Duration(i) * time.Second)
	}
	if _, err := git.FastImportCommits(workdir, gitmsg.GetExtBranch(workdir, "social"), messages, times); err != nil {
		t.Fatalf("FastImportCommits: %v", err)
	}
	return workdir
}

// countLogReads counts the log processes in workdir and the commits with the marker that they give.
func countLogReads(t *testing.T, workdir, marker string) (calls, reads *int) {
	t.Helper()
	calls, reads = new(int), new(int)
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		res, err := git.DefaultExec(ctx, dir, args)
		if dir == workdir && len(args) > 0 && args[0] == "log" && err == nil {
			*calls++
			*reads += strings.Count(res.Stdout, marker)
		}
		return res, err
	})
	t.Cleanup(restore)
	return calls, reads
}

// logHashes returns the hashes of the entries.
func logHashes(entries []LogEntry) []string {
	hashes := make([]string, len(entries))
	for i, e := range entries {
		hashes[i] = e.Hash
	}
	return hashes
}

// TestGetLogs_onePassForNoMatch: a filter that matches no entry reads each commit of the history one time.
func TestGetLogs_onePassForNoMatch(t *testing.T) {
	messages := make([]string, 300)
	for i := range messages {
		messages[i] = "logchunk post"
	}
	workdir := logHistory(t, messages)
	calls, reads := countLogReads(t, workdir, "logchunk post")
	result := GetLogs(gitmsg.ReadWorkspace(workdir), &GetLogsOptions{Limit: 20, Author: "nobody@none.example"})
	if !result.Success || len(result.Data) != 0 {
		t.Fatalf("log with no match = %+v, want no entry", result)
	}
	if *reads != len(messages) || *calls > 4 {
		t.Errorf("log with no match read %d commits of %d in %d git processes, want each commit one time in at most 4", *reads, len(messages), *calls)
	}
}

// TestGetLogs_equalsFilterThenLimit: the entries of each limit, at each border of a chunk, are the first entries of a filter of all the history, for the social branch and the timeline.
func TestGetLogs_equalsFilterThenLimit(t *testing.T) {
	messages := make([]string, 150)
	for i := range messages {
		messages[i] = "logchunk post"
		if i%7 == 0 {
			messages[i] = "logchunk comment" + logCommentHeader
		}
	}
	workdir := logHistory(t, messages)
	ws := gitmsg.ReadWorkspace(workdir)
	for _, timeline := range []bool{false, true} {
		all := GetLogs(ws, &GetLogsOptions{Limit: 1 << 20, Timeline: timeline, Types: []LogEntryType{logTypeComment}})
		if !all.Success || len(all.Data) < 20 {
			t.Fatalf("all comments, timeline %v = %d entries, want 20 or more", timeline, len(all.Data))
		}
		for _, limit := range []int{1, 2, 3, 8, 9, 10, 11, 20, len(all.Data), len(all.Data) + 1} {
			got := GetLogs(ws, &GetLogsOptions{Limit: limit, Timeline: timeline, Types: []LogEntryType{logTypeComment}})
			want := logHashes(all.Data)[:min(limit, len(all.Data))]
			if !got.Success || !slices.Equal(logHashes(got.Data), want) {
				t.Errorf("limit %d, timeline %v = %v, want %v", limit, timeline, logHashes(got.Data), want)
			}
		}
	}
}

// TestGetLogs_gitErrorIsAnError: an error and a timeout of the git log are an error of the log, not an empty history.
func TestGetLogs_gitErrorIsAnError(t *testing.T) {
	workdir := logHistory(t, []string{"logchunk post"})
	ws := gitmsg.ReadWorkspace(workdir)
	for _, cause := range []error{errors.New("exit status 128"), context.DeadlineExceeded} {
		restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
			if dir == workdir && len(args) > 0 && args[0] == "log" {
				return &git.ExecResult{}, cause
			}
			return git.DefaultExec(ctx, dir, args)
		})
		result := GetLogs(ws, &GetLogsOptions{Limit: 5})
		restore()
		if result.Success || result.Error.Code != "GIT_ERROR" {
			t.Errorf("log over the git error %v = %+v, want GIT_ERROR", cause, result)
		}
	}
}

// TestGetLogs_droppedRecordKeepsReading: a chunk where a record does not parse still counts as full, so the read goes on to an older match.
func TestGetLogs_droppedRecordKeepsReading(t *testing.T) {
	messages := make([]string, 11)
	messages[0] = "logchunk comment" + logCommentHeader
	for i := 1; i < len(messages); i++ {
		messages[i] = "logchunk post"
	}
	workdir := logHistory(t, messages)
	first := true
	restore := git.SetExecutor(func(ctx context.Context, dir string, args []string) (*git.ExecResult, error) {
		res, err := git.DefaultExec(ctx, dir, args)
		if dir == workdir && len(args) > 0 && args[0] == "log" && err == nil && first {
			first = false
			start := strings.Index(res.Stdout, "\x1E")
			end := strings.Index(res.Stdout[start+1:], "\x1E") + start + 1
			res.Stdout = res.Stdout[:start] + strings.ReplaceAll(res.Stdout[start:end], "\x1F", " ") + res.Stdout[end:]
		}
		return res, err
	})
	defer restore()
	result := GetLogs(gitmsg.ReadWorkspace(workdir), &GetLogsOptions{Limit: 1, Types: []LogEntryType{logTypeComment}})
	if !result.Success || len(result.Data) != 1 || !strings.Contains(result.Data[0].Details, "logchunk comment") {
		t.Errorf("log of a comment under a chunk with a dropped record = %+v, want the comment", result)
	}
}
