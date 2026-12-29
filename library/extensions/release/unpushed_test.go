// unpushed_test.go - The unpushed mark that each reader and each writer of release returns
package release

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// releaseMarks gives the unpushed mark of each release by its ID.
func releaseMarks(releases ...Release) map[string]bool {
	marks := map[string]bool{}
	for _, rel := range releases {
		marks[rel.ID] = rel.IsUnpushed
	}
	return marks
}

// TestUnpushed_eachReaderAndWriter: each reader and each writer of release marks a release of the workspace whose commit no branch of origin has, marks no release that origin has, and reads the set of git one time at most.
func TestUnpushed_eachReaderAndWriter(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	create := func(subject, version string) Release {
		res := CreateRelease(ws, subject, "", CreateReleaseOptions{Tag: "v" + version, Version: version})
		if !res.Success {
			t.Fatalf("CreateRelease: %s", res.Error.Message)
		}
		return res.Data
	}
	pushed := create("Pushed release", "1.0.0")
	testutil.MarkPushed(t, ws.Dir, ReleaseBranch)
	fresh := create("New release", "2.0.0")
	want := map[string]bool{pushed.ID: false, fresh.ID: true}
	body := "A new body"
	rows := []struct {
		name string
		read func() map[string]bool
	}{
		{"GetReleases", func() map[string]bool { return releaseMarks(GetReleases(ws, ws.RepoURL, ReleaseBranch, "", 0).Data...) }},
		{"GetSingleRelease of a pushed release", func() map[string]bool { return releaseMarks(GetSingleRelease(ws, "1.0.0").Data) }},
		{"GetSingleRelease", func() map[string]bool { return releaseMarks(GetSingleRelease(ws, "2.0.0").Data) }},
		{"CreateRelease", func() map[string]bool { return releaseMarks(create("Made by the row", "3.0.0")) }},
		{"EditRelease", func() map[string]bool {
			return releaseMarks(EditRelease(ws, "2.0.0", EditReleaseOptions{Body: &body}).Data)
		}},
	}
	for _, row := range rows {
		var marks map[string]bool
		reads := testutil.UnpushedReads(func() { marks = row.read() })
		if _, failed := marks[""]; failed || len(marks) == 0 {
			t.Errorf("%s returns no item", row.name)
		}
		for id, mark := range marks {
			// A release that the row made is not in the list, and origin does not have it.
			expected, listed := want[id]
			if expected = expected || !listed; mark != expected {
				t.Errorf("%s: IsUnpushed of %s = %v, want %v", row.name, id, mark, expected)
			}
		}
		if reads > 1 {
			t.Errorf("%s reads the unpushed commits of git %d times, want 1 at most", row.name, reads)
		}
	}
}

// TestUnpushed_importWriteReadsNoSet: an edit of the import, whose caller reads no value, sets no mark and starts no git process for the set.
func TestUnpushed_importWriteReadsNoSet(t *testing.T) {
	setupTestDB(t)
	ws := gitmsg.ReadWorkspace(initTestRepo(t))
	if res := CreateRelease(ws, "An imported release", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	body := "The body of the forge"
	var edited Result[Release]
	reads := testutil.UnpushedReads(func() {
		edited = EditRelease(ws, "1.0.0", EditReleaseOptions{Body: &body, Imported: true})
	})
	if !edited.Success {
		t.Fatalf("EditRelease: %s", edited.Error.Message)
	}
	if reads != 0 || edited.Data.IsUnpushed {
		t.Errorf("an edit of the import reads git %d times, with the mark %v, want no read and no mark", reads, edited.Data.IsUnpushed)
	}
}
