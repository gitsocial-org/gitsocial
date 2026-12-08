// refs_test.go - Tests of the reference texts that an import writes
package importpkg

import "testing"

// TestImportRefs_text: the milestone, issue, base and head references of an import have the text of protocol.CreateRef, with no hint, and the head keeps the fork URL as the forge gives it.
func TestImportRefs_text(t *testing.T) {
	const hash = "0123456789abcdef0123456789abcdef01234567"
	mapping := &MappingFile{Items: map[string]MappedItem{
		MappingKey("github", "milestone", "7"): {Hash: hash},
		MappingKey("github", "issue", "9"):     {Hash: hash[:12]},
	}}
	for i, tc := range [][2]string{
		{milestoneRef("7", "github", mapping), "#commit:0123456789ab"},
		{milestoneRef("8", "github", mapping), ""},
		{resolveIssueRef("9", "github", mapping), "#commit:0123456789ab"},
		{resolveIssueRef("10", "github", mapping), ""},
		{prBase(ImportPR{BaseBranch: "main"}), "#branch:main"},
		{prBase(ImportPR{}), ""},
		{prHead(ImportPR{HeadBranch: "feature"}), "#branch:feature"},
		{prHead(ImportPR{HeadRepo: "https://forge.example/Alice/Repo.git", HeadBranch: "feature/x"}), "https://forge.example/Alice/Repo.git#branch:feature/x"},
		{prHead(ImportPR{HeadRepo: "https://forge.example/a/r"}), ""},
	} {
		if tc[0] != tc[1] {
			t.Errorf("reference %d = %q, want %q", i, tc[0], tc[1])
		}
	}
}
