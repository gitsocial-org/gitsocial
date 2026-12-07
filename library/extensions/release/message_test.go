// message_test.go - Tests of the message of a new release
package release

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestCreateRelease_writesTheMessageOfReleaseMessage: CreateRelease writes the message that ReleaseMessage gives for the same options, each field of the options has its value in the stored header, the version of writerVersion and the origin fields included, and both refuse a version that is not of the spec form and an artifact name that is no plain filename with one text.
func TestCreateRelease_writesTheMessageOfReleaseMessage(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	origin := &protocol.Origin{AuthorName: "Ann", AuthorEmail: "ann@example.com", Platform: "github", Time: "2024-06-15T12:00:00Z", URL: "https://github.com/acme/widgets/releases/tag/v1.0.0"}
	for _, tc := range []struct {
		opts CreateReleaseOptions
		want map[string]string
	}{
		{CreateReleaseOptions{Tag: "nightly"}, map[string]string{"tag": "nightly"}},
		{CreateReleaseOptions{Tag: "v1.0.0", Version: "v1.0.0", Prerelease: true, Artifacts: []string{"z.tar.gz", "B.zip"}, ArtifactURL: "https://example.com/dl", Checksums: "SHA256SUMS",
			SignedBy: "Ann@Example.com", SBOM: "app.spdx.json", Labels: []string{"kind/major", "area/Net"}, Origin: origin},
			map[string]string{"tag": "v1.0.0", "version": "1.0.0", "prerelease": "true", "artifacts": "z.tar.gz,B.zip", "artifact-url": "https://example.com/dl", "checksums": "SHA256SUMS",
				"signed-by": "Ann@Example.com", "sbom": "app.spdx.json", "labels": "kind/major,area/Net",
				"origin-author-name": "Ann", "origin-author-email": "ann@example.com", "origin-platform": "github", "origin-time": "2024-06-15T12:00:00Z", "origin-url": origin.URL}},
	} {
		opts := tc.opts
		opts.AllowDuplicate = true
		if res := CreateRelease(gitmsg.ReadWorkspace(workdir), "Rëlease ✓", "Notes\n\nCloses: #1", opts); !res.Success {
			t.Fatalf("CreateRelease: %+v", res.Error)
		}
		built, err := ReleaseMessage("Rëlease ✓", "Notes\n\nCloses: #1", tc.opts)
		testutil.CheckFields(t, protocol.ParseMessage(testutil.CheckFirstVersion(t, workdir, ReleaseBranch, built, err)).Header.Fields, tc.want)
	}
	for _, opts := range []CreateReleaseOptions{{Tag: "v1", Version: "1.0"}, {Tag: "v2", Artifacts: []string{"dir/a.zip"}}, {Tag: "v3", ArtifactURL: "ftp://example.com"}} {
		res := CreateRelease(gitmsg.ReadWorkspace(workdir), "Refused", "", opts)
		_, err := ReleaseMessage("Refused", "", opts)
		if res.Success || err == nil || res.Error.Code != "INVALID_ARGUMENT" || res.Error.Message != err.Error() {
			t.Errorf("release %+v: CreateRelease %+v and ReleaseMessage %v, want one refusal", opts, res.Error, err)
		}
	}
}
