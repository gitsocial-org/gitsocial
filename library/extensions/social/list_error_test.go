// list_error_test.go - Tests of the error text of a list that cannot be read
package social

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestListReads_errorTextHasItsPrefixOnce: a list ref that names a missing object gives an error text with one copy of its prefix and the cause.
func TestListReads_errorTextHasItsPrefixOnce(t *testing.T) {
	t.Parallel()
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	ref := filepath.Join(ws.CommonDir, "refs", "gitmsg", "social", "lists", "bad", "_meta")
	if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name   string
		err    *result.Error
		prefix string
	}{
		{"GetLists", GetLists(ws).Error, "enumerate lists: "},
		{"GetList", GetList(ws, "bad").Error, "read list: "},
		{"getRepositoriesByList", getRepositoriesByList(ws, "bad").Error, "read list: "},
	} {
		text := row.err.Text()
		if !strings.HasPrefix(text, row.prefix) || strings.Count(text, row.prefix) != 1 || !strings.Contains(text, "missing object") {
			t.Errorf("%s: text %q, want one %q and the cause", row.name, text, row.prefix)
		}
	}
}

// TestDeleteList_errorTextHasItsPrefixOnce: a delete whose _meta ref is locked gives an error text with one copy of its prefix and the cause.
func TestDeleteList_errorTextHasItsPrefixOnce(t *testing.T) {
	t.Parallel()
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	testutil.SkipWithoutFilesRefBackend(t, ws.Dir)
	if res := CreateList(ws, "doomed", "Doomed"); !res.Success {
		t.Fatalf("CreateList: %+v", res.Error)
	}
	lock := filepath.Join(ws.CommonDir, "refs", "gitmsg", "social", "lists", "doomed", "_meta.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res := DeleteList(ws, "doomed")
	if res.Success {
		t.Fatal("DeleteList over a locked ref succeeded")
	}
	if text := res.Error.Text(); !strings.HasPrefix(text, "delete list: ") || strings.Count(text, "delete list: ") != 1 || !strings.Contains(text, "lock") {
		t.Errorf("DeleteList: text %q, want one %q and the cause", text, "delete list: ")
	}
}
