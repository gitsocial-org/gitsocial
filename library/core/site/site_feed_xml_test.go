// site_feed_xml_test.go - The characters that XML 1.0 forbids in a feed
package site

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// TestSiteFeed_noForbiddenXMLCharacter: an item whose subject and body hold control characters, a noncharacter and an invalid UTF-8 byte gives a feed that encoding/xml decodes to its end, with the text around them kept.
func TestSiteFeed_noForbiddenXMLCharacter(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	forbidden := "\x1b\x00\x0b\uFFFE\xff"
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "Alpha" + forbidden + "Beta\n\nGamma" + forbidden + "Delta", ts: 1000}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	raw := getKey(t, client, sitePagesFeedKey)
	decodeXMLToEnd(t, raw)
	locs := []siteSitemapEntry{{loc: "https://example.test/a" + forbidden + "b"}}
	decodeXMLToEnd(t, string(renderSiteURLSet(locs)))
	decodeXMLToEnd(t, string(renderSiteSitemapIndex(locs)))
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatalf("unmarshal the feed: %v", err)
	}
	kept := func(s, first, last string) bool { return strings.HasPrefix(s, first) && strings.HasSuffix(s, last) }
	if len(f.Entries) != 1 || !kept(f.Entries[0].Title, "Alpha", "Beta") || !kept(f.Entries[0].Content.Value, "<p>Gamma", "Delta</p>") {
		t.Errorf("the feed entries are %+v, want one entry with the title Alpha to Beta and the content Gamma to Delta", f.Entries)
	}
}

// TestSiteFeed_subjectOfOnlyForbiddenCharacters: a subject that is empty after the removal gets the type label as its title.
func TestSiteFeed_subjectOfOnlyForbiddenCharacters(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "\x1b\x0b\n\nGamma", ts: 1000}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(getKey(t, client, sitePagesFeedKey)), &f); err != nil {
		t.Fatalf("unmarshal the feed: %v", err)
	}
	if len(f.Entries) != 1 || f.Entries[0].Title == "" {
		t.Errorf("the feed entries are %+v, want one entry with a title", f.Entries)
	}
}

// decodeXMLToEnd fails the test when encoding/xml cannot read the document to its end.
func decodeXMLToEnd(t *testing.T, raw string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(raw))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("decode: %v\n%q", err, raw)
		}
	}
}
