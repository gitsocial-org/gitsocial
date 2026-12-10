// default_type_test.go - Tests of the type that the memo row stores for an item with no type
package memo

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestInsertMemoItem_typeOfResolve: a memo row with no type and one with an unknown type store the type of resolve.ItemType.
func TestInsertMemoItem_typeOfResolve(t *testing.T) {
	setupTestDB(t)
	for i, typ := range []string{"", "unknown-type"} {
		hash := []string{"b10000000000", "b20000000000"}[i]
		insertMemoTestCommit(t, "https://example.test/o/r", hash, MemoBranch)
		if err := InsertMemoItem(MemoItem{RepoURL: "https://example.test/o/r", Hash: hash, Branch: MemoBranch, Type: typ}); err != nil {
			t.Fatal(err)
		}
		item, err := GetMemoItem(protocol.CommitKey{RepoURL: "https://example.test/o/r", Hash: hash})
		if err != nil {
			t.Fatal(err)
		}
		if want := resolve.ItemType("memo", typ); item.Type != want {
			t.Errorf("type of %q = %q, want %q", typ, item.Type, want)
		}
	}
}
