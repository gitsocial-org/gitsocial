// pm_subject_test.go - Tests that the subject of a parent issue that the CLI shows is the subject of the library
package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// pmSubjectMessages are the messages of an issue whose subject the clients show: a plain one, and three whose clean content has a new header line when it is cleaned again.
func pmSubjectMessages() map[string]string {
	header := "\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""
	return map[string]string{
		"plain":                    "Fix the parser\n\nThe body." + header,
		"spaces before the header": "  GitMsg: is the name of the trailer\n\nThe body." + header,
		"a carriage return":        "\rGitMsg: after a carriage return\n\nThe body." + header,
		"a tab":                    "\tGitMsg: after a tab\n\nThe body." + header,
	}
}

// TestPMSubject_clientEqualsTheLibrary checks that the parent line of pm issue show gives the subject of the library for each message, with the short reference.
func TestPMSubject_clientEqualsTheLibrary(t *testing.T) {
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	const repo = "https://github.com/test/subjects"
	n := 0
	for name, message := range pmSubjectMessages() {
		n++
		key := protocol.CommitKey{RepoURL: repo, Hash: fmt.Sprintf("a%011x", n)}
		if err := cache.InsertCommits([]cache.Commit{{Hash: key.Hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "A", AuthorEmail: "a@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: key.Hash, Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem: %v", err)
		}
		item, err := pm.GetPMItem(key)
		if err != nil {
			t.Fatalf("GetPMItem: %v", err)
		}
		subject := pm.PMItemToIssue(*item).Subject
		short := protocol.FormatShortRef(protocol.CreateRef(protocol.RefTypeCommit, key.Hash, repo, "gitmsg/pm"), "")
		if got, want := formatParentDisplay(protocol.ResolvedRef{RepoURL: repo, Hash: key.Hash, Branch: "gitmsg/pm"}), subject+"  "+short; subject == "" || got != want {
			t.Errorf("%s: the parent line = %q, want the subject of the library %q", name, got, want)
		}
	}
}
