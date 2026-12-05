// list_add_old_test.go - Tests of a list add that only removes a member stored with user information
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestAddListMember_onlyRemovesAnOldMember: when a member stored with user information comes before a clean member of the same repository, an add removes the old member and answers with a success that names the clean member.
func TestAddListMember_onlyRemovesAnOldMember(t *testing.T) {
	t.Parallel()
	const old = "https://abc:tok@example.invalid/o/r.git#branch:main"
	const clean = "https://example.invalid/o/r.git#branch:dev"
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	for _, member := range []string{old, clean} {
		if err := gitmsg.AddListMember(ws.Dir, socialExtension, "follow", member); err != nil {
			t.Fatalf("AddListMember(%s) error = %v", member, err)
		}
	}
	if list := GetList(ws, "follow"); !list.Success || list.Data == nil || len(list.Data.Repositories) != 2 || list.Data.Repositories[0] != old {
		t.Fatalf("GetList() = %+v, want the old member first", list)
	}
	if res, removed := AddRepositoryToList(ws, "follow", "https://example.invalid/o/r", "main", false); !res.Success || !removed || res.Data != clean {
		t.Errorf("AddRepositoryToList() = %+v, removed %v, want a success that names %s and the fact", res, removed, clean)
	}
	if list := GetList(ws, "follow"); !list.Success || list.Data == nil || len(list.Data.Repositories) != 1 || list.Data.Repositories[0] != clean {
		t.Errorf("GetList() after the add = %+v, want only %s", list, clean)
	}
}
