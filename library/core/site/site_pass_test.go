// site_pass_test.go - one site pass for each entry: its failures withhold the skip marker
package site

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// hookOutcome is the input of the hook of a push that left the bucket at its present refs.
func hookOutcome(t *testing.T, client *objstore.Client) objstore.PushOutcome {
	t.Helper()
	return objstore.PushOutcome{Client: client, Refs: pagesRefs(client, t), ManifestOK: true}
}

// testSitePass runs a site pass over the bucket with the guard on and no transport of a helper, the pass of the tests that seed no publish.
func testSitePass(client *objstore.Client, ov objstore.SiteOverride, progress objstore.Progress, store string) (complete bool, err error) {
	_, complete, _, err = sitePass(passInputs{client: client, cfg: SiteCustomization{Publish: "true"}, ov: ov, avatarStore: store, progress: progress, note: progress})
	return complete, err
}

// TestSitePass_itemsErrorWithholdsTheMarker: a hook pass whose write of an items index fails stamps no skip marker, and the next pass brings the index to its ref.
func TestSitePass_itemsErrorWithholdsTheMarker(t *testing.T) {
	client, bucket := testClient(t)
	first := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "first post"}})
	seedPagesConfig(t, client, map[string]any{"publish": "true"})
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	if up, _ := siteMaintenanceUpToDate(client, "", mustSiteVersion(t), objstore.SiteOverride{}); !up {
		t.Fatal("precondition: the first pass stamped no marker")
	}
	tip := seedSocialMessages(t, client, first[0], []pageMsgSpec{{msg: "second post"}})[0]
	bucket.FlakyPut(siteItemsManifestKey("social"), 3)
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	if up, _ := siteMaintenanceUpToDate(client, "", mustSiteVersion(t), objstore.SiteOverride{}); up {
		t.Error("a pass whose items index write failed stamped the skip marker")
	}
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	if m, err := readItemsManifest(client, "", "social"); err != nil || m == nil || m.Tip != tip {
		t.Errorf("the items index after the next pass = %v, %v, want the tip %s", m, err, tip)
	}
}

// TestSitePass_markerOverTheListingOfThePass: a push of another clone between the refs view of a hook and its marker check is in the index of that pass, so the marker never hides it.
func TestSitePass_markerOverTheListingOfThePass(t *testing.T) {
	client, _ := testClient(t)
	first := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "first post"}})
	seedPagesConfig(t, client, map[string]any{"publish": "true"})
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	view := pagesRefs(client, t)
	tip := seedSocialMessages(t, client, first[0], []pageMsgSpec{{msg: "post of another clone"}})[0]
	PostPushMaintenance(gitmsg.Workspace{}, objstore.PushOutcome{Client: client, Refs: view, ManifestOK: true}, "", nil, nil)
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	if m, err := readItemsManifest(client, "", "social"); err != nil || m == nil || m.Tip != tip {
		t.Errorf("the social index after the hook of the other clone = %v, %v, want the tip %s", m, err, tip)
	}
}
