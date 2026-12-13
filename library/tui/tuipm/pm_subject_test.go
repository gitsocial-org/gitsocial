// pm_subject_test.go - Tests that the subject of a linked issue that the TUI shows is the subject of the library
package tuipm

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPMSubject_clientEqualsTheLibrary checks that the row of a linked issue in the issue detail gives the subject of the library, with the short reference, for a plain message and for three whose clean content has a new header line when it is cleaned again.
func TestPMSubject_clientEqualsTheLibrary(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = "https://github.com/test/subjects"
	header := "\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\""
	messages := map[string]string{
		"plain":                    "Fix the parser\n\nThe body." + header,
		"spaces before the header": "  GitMsg: is the name of the trailer\n\nThe body." + header,
		"a carriage return":        "\rGitMsg: after a carriage return\n\nThe body." + header,
		"a tab":                    "\tGitMsg: after a tab\n\nThe body." + header,
	}
	n := 0
	for name, message := range messages {
		n++
		key := protocol.CommitKey{RepoURL: repo, Hash: fmt.Sprintf("b%011x", n)}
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
		ref := protocol.ResolvedRef{RepoURL: repo, Hash: key.Hash, Branch: "gitmsg/pm"}
		issue := pm.Issue{Related: []protocol.ResolvedRef{ref}}
		rows := renderLinkRows("Related", issue.Related, linkedItems(&issue), "", tuicore.RowStyles{}, nil)
		short := protocol.FormatShortRef(protocol.CreateRef(protocol.RefTypeCommit, key.Hash, repo, "gitmsg/pm"), "")
		if len(rows) != 1 || subject == "" || !strings.HasSuffix(ansi.Strip(rows[0]), subject+"  "+short) {
			t.Errorf("%s: the row = %q, want the subject of the library %q", name, rows, subject)
		}
	}
}
