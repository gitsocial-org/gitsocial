// refs_broken_test.go - Tests that a ref manifest that does not parse reads as absent and the next push or site pass writes it again
package objstore

import (
	"io"
	"testing"
)

// TestRefManifest_brokenReadsAsAbsent checks that a ref manifest that does not parse reads as absent, and that the push list and the rebuild of the site pass each write it again from the listing.
func TestRefManifest_brokenReadsAsAbsent(t *testing.T) {
	client, _ := testClient(t)
	seedPlainRefs(t, client, 2)
	if err := client.Put(bucketRefsKey, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	if claims, _, err := readClaimsWithETag(client, bucketRefsKey); err != nil || claims != nil {
		t.Fatalf("read of a manifest that does not parse = %v, %v, want absent with no error", claims, err)
	}
	h := &remoteHelper{client: client, prefix: ""}
	if err := h.list(io.Discard, true); err != nil {
		t.Fatalf("push list: %v", err)
	}
	if claims, found := readClaimsDoc(client, bucketRefsKey); !found || len(claims) != 2 {
		t.Errorf("manifest after the push list = %v, want the 2 refs of the listing", claims)
	}
	if err := client.Put(bucketRefsKey, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	if _, err := RebuildRefManifest(client, "", nil); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if claims, found := readClaimsDoc(client, bucketRefsKey); !found || len(claims) != 2 {
		t.Errorf("manifest after the rebuild = %v, want the 2 refs of the listing", claims)
	}
}
