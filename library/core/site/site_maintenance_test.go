// site_maintenance_test.go - the post-push hook's marker discipline: a pass whose
// transport half lost the ref manifest writes it, then stamps the skip marker.

package site

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// TestPostPushMaintenance_FailedManifestIsWrittenByThePass: a pass told the ref
// manifest was lost writes the manifest from a listing, as the site step does,
// so the marker that it stamps covers a current manifest.
func TestPostPushMaintenance_FailedManifestIsWrittenByThePass(t *testing.T) {
	client, bucket := testClient(t)
	seedSiteBucket(t, client)
	refs, err := objstore.ReadRemoteRefs(client, "")
	if err != nil {
		t.Fatalf("read seeded refs: %v", err)
	}
	out := objstore.PushOutcome{
		Client:   client,
		Refs:     refs,
		Updates:  map[string]string{"refs/heads/gitmsg/social": refs["refs/heads/gitmsg/social"]},
		Override: objstore.SiteOverride{Publish: "true"},
	}
	PostPushMaintenance(gitmsg.Workspace{}, out, "", nil, nil)
	if bucket.PutCount(bucketRefsKey) == 0 {
		t.Error("a pass whose manifest write failed did not write the manifest")
	}
	if _, ok := readSitePushState(client, ""); !ok {
		t.Error("a complete pass that wrote the manifest stamped no marker")
	}
}
