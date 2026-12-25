// site_parity_test.go - writer/reader parity invariants: subject/header, the feedback card, the release head and the detail head.
// The Go writer's subjectOf / extractHeaderLine (site_items.go) and the JS
// reader's cleanContent / parseGitmsg (site/gs-core.js) must derive the same
// subject and GitMsg header line from a commit message. This test pins the Go
// half against the SAME shared fixtures (sitetest/parity_fixtures.json) the JS
// unit half (sitetest/unit_parity.js) asserts, so the two implementations are
// checked against one ground truth on the hard cases: a gpgsig-bearing commit,
// a CRLF-line-ending commit, and the empty-subject "body starts with GitMsg: "
// case.

package site

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// parityMessageCase pins the subject/header expected from a raw commit message.
type parityMessageCase struct {
	Name          string `json:"name"`
	Message       string `json:"message"`
	ExpectSubject string `json:"expectSubject"`
	ExpectHeader  string `json:"expectHeader"`
}

// parityRawObjectCase pins the subject/header expected from a full loose-object
// commit text (header/message split included).
type parityRawObjectCase struct {
	Name          string `json:"name"`
	CommitText    string `json:"commitText"`
	ExpectSubject string `json:"expectSubject"`
	ExpectHeader  string `json:"expectHeader"`
}

// parityFeedbackCase pins the verdict and anchor label a feedback card's header yields.
type parityFeedbackCase struct {
	Name             string            `json:"name"`
	Header           map[string]string `json:"header"`
	ExpectVerdict    string            `json:"expectVerdict"`
	ExpectSuggestion bool              `json:"expectSuggestion"`
	ExpectAnchor     string            `json:"expectAnchor"`
}

// parityReleaseHeadCase pins the subject and version chip a release head yields.
type parityReleaseHeadCase struct {
	Name              string            `json:"name"`
	Header            map[string]string `json:"header"`
	FirstLine         string            `json:"firstLine"`
	ExpectSubject     string            `json:"expectSubject"`
	ExpectVersionChip string            `json:"expectVersionChip"`
}

// parityChip pins one head chip's class and label.
type parityChip struct {
	Class string `json:"class"`
	Label string `json:"label"`
}

// parityDetailHeadCase pins the subject and chips one item type's detail head yields.
type parityDetailHeadCase struct {
	Name          string            `json:"name"`
	Ext           string            `json:"ext"`
	Header        map[string]string `json:"header"`
	Retracted     bool              `json:"retracted"`
	FirstLine     string            `json:"firstLine"`
	ExpectSubject string            `json:"expectSubject"`
	ExpectChips   []parityChip      `json:"expectChips"`
	ExpectHref    string            `json:"expectHref"`
}

// parityFeedbackFileCase pins the file route a feedback's chip opens through its pull request.
type parityFeedbackFileCase struct {
	Name      string            `json:"name"`
	Header    map[string]string `json:"header"`
	PR        map[string]string `json:"pr"`
	ExpectRef string            `json:"expectRef"`
}

// parityAuthorCase pins the label and title an author bit yields.
type parityAuthorCase struct {
	Name        string `json:"name"`
	Author      string `json:"author"`
	Email       string `json:"email"`
	ExpectLabel string `json:"expectLabel"`
	ExpectTitle string `json:"expectTitle"`
	ExpectHref  string `json:"expectHref"`
}

// parityMetaRow pins the meta row skeleton: its bit classes in order, a detail page's, the route of a comment's hash, the edited rows', and its author cases.
type parityMetaRow struct {
	Bits             []string           `json:"bits"`
	EditedBits       []string           `json:"editedBits"`
	PageBits         []string           `json:"pageBits"`
	PageEditedBits   []string           `json:"pageEditedBits"`
	CommentHashRoute string             `json:"commentHashRoute"`
	Authors          []parityAuthorCase `json:"authors"`
}

// parityDefaultTitle pins the name a site with no configured title takes.
type parityDefaultTitle struct {
	Name        string `json:"name"`
	Base        string `json:"base"`
	ExpectTitle string `json:"expectTitle"`
}

// parityRowGlyphCase pins the type glyph class and title a row carries.
type parityRowGlyphCase struct {
	Name        string            `json:"name"`
	Ext         string            `json:"ext"`
	Header      map[string]string `json:"header"`
	ExpectClass string            `json:"expectClass"`
	ExpectTitle string            `json:"expectTitle"`
}

// parityReleaseRowCase pins the asset count a release row carries.
type parityReleaseRowCase struct {
	Name        string `json:"name"`
	Artifacts   string `json:"artifacts"`
	ExpectLabel string `json:"expectLabel"`
}

// parityCardSkeletonCase pins the head slots one item type's list row fills and the word that ends its author line; an empty ExpectHead is a body-only row.
type parityCardSkeletonCase struct {
	Name          string            `json:"name"`
	Ext           string            `json:"ext"`
	Header        map[string]string `json:"header"`
	FirstLine     string            `json:"firstLine"`
	ExpectHead    []string          `json:"expectHead"`
	ExpectMarker  string            `json:"expectMarker"`
	ExpectExcerpt string            `json:"expectExcerpt"`
}

// parityCardSkeleton pins the one card shape: its part order, its head's slot order, the body-only part order, and a case per item type.
type parityCardSkeleton struct {
	Parts         []string                 `json:"parts"`
	Head          []string                 `json:"head"`
	BodyOnlyParts []string                 `json:"bodyOnlyParts"`
	Cases         []parityCardSkeletonCase `json:"cases"`
}

// parityAvatarCase pins the hue class and the initials both renderers give one author.
type parityAvatarCase struct {
	Name           string `json:"name"`
	Author         string `json:"author"`
	Email          string `json:"email"`
	ExpectClass    string `json:"expectClass"`
	ExpectInitials string `json:"expectInitials"`
}

// parityAvatarKeyCase pins the avatar key both renderers give one email.
type parityAvatarKeyCase struct {
	Name   string `json:"name"`
	Email  string `json:"email"`
	Expect string `json:"expect"`
}

// parityItemCounts pins the sidebar count per list for a set of top-level items.
type parityItemCounts struct {
	Items []struct {
		Ext       string `json:"ext"`
		Type      string `json:"type"`
		State     string `json:"state"`
		Subject   string `json:"subject"`
		Origin    string `json:"origin"`
		TS        int64  `json:"ts"`
		Retracted bool   `json:"retracted"`
	} `json:"items"`
	Expect map[string]int `json:"expect"`
}

// parityAdopted pins an adopted copy's row.
type parityAdopted struct {
	Message        string   `json:"message"`
	Committer      string   `json:"committer"`
	CommitterEmail string   `json:"committerEmail"`
	ExpectAuthor   string   `json:"expectAuthor"`
	ExpectBits     []string `json:"expectBits"`
	ExpectAdopted  string   `json:"expectAdopted"`
	ExpectHref     string   `json:"expectHref"`
	ExpectEntry    struct {
		AdoptedAuthor string `json:"adoptedAuthor"`
		AdoptedEmail  string `json:"adoptedEmail"`
		AdoptedTime   string `json:"adoptedTime"`
	} `json:"expectEntry"`
	PlainIssueTime int64 `json:"plainIssueTime"`
}

// parityHomeRows pins how many root entries the home section shows before its chevron.
type parityHomeRows struct {
	Limit int `json:"limit"`
}

// parityBodyBlock pins one block a release body splits into: prose lines, or commit rows.
type parityBodyBlock struct {
	Lines []string        `json:"lines"`
	Notes []parityNoteRow `json:"notes"`
}

// parityNoteRow pins one commit row a release body yields.
type parityNoteRow struct {
	Hash string `json:"hash"`
	Text string `json:"text"`
}

// parityReleaseNotesCase pins the blocks one release body renders as.
type parityReleaseNotesCase struct {
	Name   string            `json:"name"`
	Body   string            `json:"body"`
	Expect []parityBodyBlock `json:"expect"`
}

// parityAssetRow pins one asset row: its name, its link and its kind chip.
type parityAssetRow struct {
	Name string `json:"name"`
	Href string `json:"href"`
	Chip string `json:"chip"`
}

// parityReleaseAssetsCase pins the asset rows one release header yields.
type parityReleaseAssetsCase struct {
	Name            string            `json:"name"`
	Header          map[string]string `json:"header"`
	ExpectArtifacts []parityAssetRow  `json:"expectArtifacts"`
	ExpectExtra     []parityAssetRow  `json:"expectExtra"`
	ExpectSignedBy  string            `json:"expectSignedBy"`
}

// parityMarkdownPath pins whether a path renders as prose on both surfaces.
type parityMarkdownPath struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	ExpectProse bool   `json:"expectProse"`
}

// parityMDXStripCase pins the source a prose or MDX document renders from, once a strip has run over it.
type parityMDXStripCase struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Expect string `json:"expect"`
}

// parityListCase pins the elements and the text of one list, with no attributes and no white space between blocks.
type parityListCase struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Expect string `json:"expect"`
}

// parityAdmonitionCase pins the ::: component one markdown source yields on both renderers.
type parityAdmonitionCase struct {
	Name          string `json:"name"`
	Source        string `json:"source"`
	ExpectClass   string `json:"expectClass"`
	ExpectTitle   string `json:"expectTitle"`
	ExpectBodyHas string `json:"expectBodyHas"`
}

// parityPRDiff pins the Files changed section both renderers build: its head, the file cap, the shared slots of a file row, the status letters, the hunk head form, the notice variant's parts, the notice wording and the generated files.
type parityPRDiff struct {
	Head          string            `json:"head"`
	FileCap       int               `json:"fileCap"`
	RowSlots      []string          `json:"rowSlots"`
	StatusLetters map[string]string `json:"statusLetters"`
	HunkHeads     []struct {
		Name   string `json:"name"`
		Line   string `json:"line"`
		Expect string `json:"expect"`
	} `json:"hunkHeads"`
	NoticeParts    []string          `json:"noticeParts"`
	Notices        map[string]string `json:"notices"`
	GeneratedLabel string            `json:"generatedLabel"`
	Generated      []struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		FirstLine string `json:"firstLine"`
		Expect    bool   `json:"expect"`
	} `json:"generated"`
}

// parityRefTokenCase pins the refs and mentions one free text carries on both renderers.
type parityRefTokenCase struct {
	Name           string   `json:"name"`
	Text           string   `json:"text"`
	ExpectRefs     []string `json:"expectRefs"`
	ExpectMentions []string `json:"expectMentions"`
}

// parityPageBodyCase pins the ref and URL anchors one body carries on the page and in the app.
type parityPageBodyCase struct {
	Name       string   `json:"name"`
	Text       string   `json:"text"`
	ExpectRefs []string `json:"expectRefs"`
	ExpectURLs []string `json:"expectURLs"`
}

// parityRowTextCase pins the first line a comment, feedback, repost or quote carries as its row text on both renderers.
type parityRowTextCase struct {
	Name    string `json:"name"`
	Message string `json:"message"`
	Expect  string `json:"expect"`
}

// parityRowBit pins one bit of a definition row: its text, and its href and rel when it links.
type parityRowBit struct {
	Text string `json:"text"`
	Href string `json:"href"`
	Rel  string `json:"rel"`
}

// parityItemRow pins one definition row of an item page: its key and its bits.
type parityItemRow struct {
	Key  string         `json:"key"`
	Bits []parityRowBit `json:"bits"`
}

// parityItemChip pins one chip of a chip row: its kind, value class, relation word, glyph, label, link and rel, and the linked sides of a branch pair.
type parityItemChip struct {
	Kind  string         `json:"kind"`
	Class string         `json:"class"`
	Word  string         `json:"word"`
	Glyph string         `json:"glyph"`
	Text  string         `json:"text"`
	Href  string         `json:"href"`
	Rel   string         `json:"rel"`
	Parts []parityRowBit `json:"parts"`
}

// parityChipKindCase pins the class, glyph and text both renderers give the first chip of one kind that a header yields.
type parityChipKindCase struct {
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Ext    string            `json:"ext"`
	Header map[string]string `json:"header"`
	Kind   string            `json:"kind"`
	Class  string            `json:"class"`
	Glyph  string            `json:"glyph"`
	Label  string            `json:"label"`
}

// parityItemPageMetaCase pins the definition rows and the chip row one item's header yields on the page and in the app.
type parityItemPageMetaCase struct {
	Name        string            `json:"name"`
	Ext         string            `json:"ext"`
	Header      map[string]string `json:"header"`
	ExpectRows  []parityItemRow   `json:"expectRows"`
	ExpectChips []parityItemChip  `json:"expectChips"`
}

// parityCountChipsCase pins the count chips one item carries on a card and a static entry.
type parityCountChipsCase struct {
	Name   string            `json:"name"`
	Ext    string            `json:"ext"`
	Header map[string]string `json:"header"`
	Sub    int               `json:"sub"`
	Issues int               `json:"issues"`
	Counts struct {
		Comments         int `json:"comments"`
		Reposts          int `json:"reposts"`
		Quotes           int `json:"quotes"`
		Approved         int `json:"approved"`
		ChangesRequested int `json:"changesRequested"`
	} `json:"counts"`
	ExpectChips []string `json:"expectChips"`
}

// parityFixtures is the shared fixture file shape.
type parityFixtures struct {
	CountChips     []parityCountChipsCase                `json:"countChips"`
	RefTokens      []parityRefTokenCase                  `json:"refTokens"`
	PageBodyRefs   []parityPageBodyCase                  `json:"pageBodyRefs"`
	RowText        []parityRowTextCase                   `json:"rowText"`
	ItemPageMeta   []parityItemPageMetaCase              `json:"itemPageMeta"`
	ChipKinds      []parityChipKindCase                  `json:"chipKinds"`
	PRDiff         parityPRDiff                          `json:"prDiff"`
	MessageCases   []parityMessageCase                   `json:"messageCases"`
	RawObjectCases []parityRawObjectCase                 `json:"rawObjectCases"`
	FeedbackCards  []parityFeedbackCase                  `json:"feedbackCards"`
	FeedbackFiles  []parityFeedbackFileCase              `json:"feedbackFileRefs"`
	ReleaseHeads   []parityReleaseHeadCase               `json:"releaseHeads"`
	DetailHeads    []parityDetailHeadCase                `json:"detailHeads"`
	RowHeads       []parityDetailHeadCase                `json:"rowHeads"`
	MetaRow        parityMetaRow                         `json:"metaRow"`
	DefaultTitles  []parityDefaultTitle                  `json:"defaultTitles"`
	RowGlyphs      []parityRowGlyphCase                  `json:"rowGlyphs"`
	ReleaseRows    []parityReleaseRowCase                `json:"releaseRows"`
	ReleaseNotes   []parityReleaseNotesCase              `json:"releaseNotes"`
	ReleaseAssets  []parityReleaseAssetsCase             `json:"releaseAssets"`
	CardSkeleton   parityCardSkeleton                    `json:"cardSkeleton"`
	Avatars        []parityAvatarCase                    `json:"avatars"`
	AvatarKeys     []parityAvatarKeyCase                 `json:"avatarKeys"`
	HomeRows       parityHomeRows                        `json:"homeRows"`
	Adopted        parityAdopted                         `json:"adopted"`
	ItemCounts     parityItemCounts                      `json:"itemCounts"`
	MarkdownPaths  []parityMarkdownPath                  `json:"markdownPaths"`
	MDXStrip       []parityMDXStripCase                  `json:"mdxStrip"`
	FrontMatter    []parityMDXStripCase                  `json:"frontMatter"`
	Lists          []parityListCase                      `json:"lists"`
	Admonitions    []parityAdmonitionCase                `json:"admonitions"`
	ListEmpty      map[string]string                     `json:"listEmpty"`
	ListHeadings   map[string]string                     `json:"listHeadings"`
	RouteTitles    []parityRouteTitleCase                `json:"routeTitles"`
	TreeIcons      []parityTreeIconCase                  `json:"treeIcons"`
	MarkdownLinks  parityMarkdownLinks                   `json:"markdownLinks"`
	MarkdownImages []parityMarkdownImageCase             `json:"markdownImages"`
	TypeGlyphs     []struct{ Type, State, Glyph string } `json:"typeGlyphs"`
	LFSPointers    []struct {
		Name, Text string
		Expect     bool
	} `json:"lfsPointers"`
	LinkRefDefs   []struct{ Name, Content, Expect string }       `json:"linkRefDefs"`
	PageHeadSlots []parityHeadSlotsCase                          `json:"pageHeadSlots"`
	RowHeadSlots  []parityHeadSlotsCase                          `json:"rowHeadSlots"`
	FaviconHrefs  []struct{ Name, Base, Favicon, Expect string } `json:"faviconHrefs"`
	QuoteBoxes    []parityQuoteBoxCase                           `json:"quoteBoxes"`
	ItemPages     []parityItemPageCase                           `json:"itemPages"`
	AuthorLabels  parityAuthorLabels                             `json:"authorLabels"`
	AuthorIdents  []parityAuthorIdentCase                        `json:"authorIdents"`
	Marks         parityMarks                                    `json:"marks"`
}

// parityAuthorIdentCase is the author lines of one commit and the name, email and time that git log gives for them.
type parityAuthorIdentCase struct {
	Name        string   `json:"name"`
	Lines       []string `json:"lines"`
	ExpectName  string   `json:"expectName"`
	ExpectEmail string   `json:"expectEmail"`
	ExpectTime  int64    `json:"expectTime"`
}

// parityAuthorLabels pins the label of an author and the text of an adopted bit with the verified glyph removed.
type parityAuthorLabels struct {
	Labels []struct {
		Name, Author, Email, ExpectLabel string
	} `json:"labels"`
	Adopted []struct {
		Name, Adopts, ExpectText string
	} `json:"adopted"`
}

// parityItemPageCase is one message of an extension and whether the push writes a page for it.
type parityItemPageCase struct {
	Name   string            `json:"name"`
	Ext    string            `json:"ext"`
	Fields map[string]string `json:"fields"`
	Expect bool              `json:"expect"`
}

// parityQuoteBoxCase is one case of the quote box: the message that quotes, which builder of the app makes it, whether a page builds it, and its variant, head and body class.
type parityQuoteBoxCase struct {
	Name      string   `json:"name"`
	Page      bool     `json:"page"`
	Message   string   `json:"message"`
	Variant   string   `json:"variant"`
	HeadClass string   `json:"headClass"`
	Head      []string `json:"head"`
	BodyClass string   `json:"bodyClass"`
}

// parityHeadSlotsCase pins how a head splits its chips: the chips of the meta line, then the chips that lead the chip row.
type parityHeadSlotsCase struct {
	Name       string            `json:"name"`
	Ext        string            `json:"ext"`
	Header     map[string]string `json:"header"`
	Retracted  bool              `json:"retracted"`
	Head       string            `json:"head"`
	ExpectMeta []parityChip      `json:"expectMeta"`
	ExpectRow  []parityChip      `json:"expectRow"`
}

// parityRouteTitleCase is one route, the site title and the subject of its item, and the <title> its page and the app give it.
type parityRouteTitleCase struct {
	Name      string            `json:"name"`
	Route     string            `json:"route"`
	Ext       string            `json:"ext"`
	Header    map[string]string `json:"header"`
	FirstLine string            `json:"firstLine"`
	Site      string            `json:"site"`
	Expect    string            `json:"expect"`
}

// parityMarkdownLinks is one document, its site, the published pages and the href each raw link takes.
type parityMarkdownLinks struct {
	Doc    string            `json:"doc"`
	Base   string            `json:"base"`
	Branch string            `json:"branch"`
	Pages  map[string]string `json:"pages"`
	Cases  []struct {
		Name   string `json:"name"`
		Raw    string `json:"raw"`
		Expect string `json:"expect"`
	} `json:"cases"`
}

// parityMarkdownImageCase is one markdown body and the src and referrerpolicy of each image that has one of the two.
type parityMarkdownImageCase struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	Expect []string `json:"expect"`
}

// parityTreeIconCase is one root entry and the icon key and hue class both renderers give it.
type parityTreeIconCase struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Key   string `json:"key"`
	Color string `json:"color"`
}

// loadParityFixtures reads the shared JSON fixtures the JS half also consumes.
func loadParityFixtures(t *testing.T) parityFixtures {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("sitetest", "parity_fixtures.json"))
	if err != nil {
		t.Fatalf("read parity fixtures: %v", err)
	}
	var f parityFixtures
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("parse parity fixtures: %v", err)
	}
	return f
}

// TestParitySubjectHeader asserts subjectOf / extractHeaderLine match the pinned
// expected values from a raw commit message.
func TestParitySubjectHeader(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.MessageCases) == 0 {
		t.Fatal("no message cases in parity fixtures")
	}
	for _, c := range f.MessageCases {
		t.Run(c.Name, func(t *testing.T) {
			if got := subjectOf(c.Message); got != c.ExpectSubject {
				t.Errorf("subjectOf = %q, want %q", got, c.ExpectSubject)
			}
			if got := extractHeaderLine(c.Message); got != c.ExpectHeader {
				t.Errorf("extractHeaderLine = %q, want %q", got, c.ExpectHeader)
			}
		})
	}
}

// TestParityListHeadings pins every list page's heading to the fixture the app's
// LIST_HEADINGS is checked against (unit_parity.js); the app heads more routes than the page layer lists.
func TestParityListHeadings(t *testing.T) {
	f := loadParityFixtures(t)
	lists := append(append([]sitePageList(nil), sitePageLists...), siteCommitsList)
	for _, list := range lists {
		tab := strings.TrimPrefix(list.Route, "/")
		if want, ok := f.ListHeadings[tab]; !ok || want != list.NavLabel {
			t.Errorf("%s: heading %q, fixture %q", tab, list.NavLabel, want)
		}
	}
}

// TestParityRouteTitles pins the <title> of each page kind to the fixture the app's routeTitle is checked against (unit_parity.js); a route with no page takes the site title.
func TestParityRouteTitles(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RouteTitles) == 0 {
		t.Fatal("no route title cases in parity fixtures")
	}
	for _, c := range f.RouteTitles {
		t.Run(c.Name, func(t *testing.T) {
			site := sitePageSite{Title: c.Site, URL: "https://example.com/"}
			got := site.Title
			if c.Ext != "" {
				short := strings.TrimSuffix(strings.TrimPrefix(c.Route, "commit:"), "@gitmsg/"+c.Ext)
				msg := &sitePageMsg{Ext: c.Ext, SHA: short + strings.Repeat("0", 28), Short: short, Message: c.FirstLine, Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
				it := &sitePageItem{Msg: msg, Resolved: msg}
				roots := map[string][]*sitePageItem{c.Ext: {it}}
				list := sitePageLists[slices.IndexFunc(sitePageLists, func(l sitePageList) bool { return l.Ext == c.Ext })]
				got = buildSiteItemPage(it, list, site, siteItemPageTitles(roots, nil), siteRefTypes(roots), nil, nil).Chrome.Title
			} else if i := slices.IndexFunc(sitePageLists, func(l sitePageList) bool { return l.Route == c.Route }); i >= 0 {
				got = buildSiteListHeadPage(sitePageLists[i], site, nil, 0, 0, nil, nil, nil).Chrome.Title
			} else if c.Route == siteCommitsRoute {
				got = buildSiteCommitsHeadPage(site, nil, "main", 0, 0).Chrome.Title
			} else if n, ok := strings.CutPrefix(c.Route, siteCommitsRoute+"/"); ok {
				page, _ := strconv.Atoi(n)
				got = buildSiteCommitsSealedPage(site, nil, "main", page, page).Chrome.Title
			}
			if got != c.Expect {
				t.Errorf("title = %q, want %q", got, c.Expect)
			}
		})
	}
}

// parityBitClasses lists the first class of a meta row's leading bits, the form both halves compare.
func parityBitClasses(bits []sitePageBit, n int) []string {
	out := make([]string, 0, n)
	for _, b := range bits[:min(n, len(bits))] {
		out = append(out, strings.SplitN(b.Class, " ", 2)[0])
	}
	return out
}

// TestParityMetaRow asserts the page layer's meta rows lead with the skeleton
// unit_parity.js and verify_styles.js pin on the app's own side.
func TestParityMetaRow(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.MetaRow.Bits) == 0 || len(f.MetaRow.PageBits) == 0 || len(f.MetaRow.Authors) == 0 {
		t.Fatal("no meta row case in parity fixtures")
	}
	for _, c := range f.MetaRow.Authors {
		t.Run(c.Name, func(t *testing.T) {
			bit := sitePageAuthorBit(&sitePageMsg{Author: c.Author, Email: c.Email})
			if bit.Class != "author" || bit.Text != c.ExpectLabel || bit.Title != c.ExpectTitle || bit.Href != "" {
				t.Errorf("author bit = %+v, want class author, text %q, title %q, no href", bit, c.ExpectLabel, c.ExpectTitle)
			}
			want := ""
			if c.ExpectHref != "" {
				want = "../index.html" + c.ExpectHref
			}
			if link := sitePageAuthorLink(&sitePageMsg{Author: c.Author, Email: c.Email}); link.Href != want || link.Text != bit.Text || link.Title != bit.Title {
				t.Errorf("author link = %+v, want href %q with the bit's text and title", link, want)
			}
		})
	}
	msg := &sitePageMsg{Ext: "pm", SHA: strings.Repeat("b", 40), Short: strings.Repeat("b", 12), Message: "An issue", Header: &protocol.Header{Ext: "pm", Fields: map[string]string{"type": "issue"}}}
	it := &sitePageItem{Msg: msg, Resolved: msg}
	want := strings.Join(f.MetaRow.Bits, ",")
	if got, page := strings.Join(parityBitClasses(siteItemPageMeta(it), len(f.MetaRow.PageBits)), ","), strings.Join(f.MetaRow.PageBits, ","); got != page {
		t.Errorf("item page meta bits = %q, want %q", got, page)
	}
	row := buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil)
	if got := strings.Join(parityBitClasses(row.Meta, len(f.MetaRow.Bits)), ","); got != want {
		t.Errorf("list row meta bits = %q, want %q", got, want)
	}
	if row.Meta[2].Href != "../i/"+msg.Short+".html" {
		t.Errorf("list row hash href = %q, want the item's own page", row.Meta[2].Href)
	}
	comment := &sitePageMsg{Ext: "social", SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: "A comment", Header: &protocol.Header{Ext: "social", Fields: map[string]string{"type": "comment"}}}
	reply := buildSiteReply(&sitePageItem{Msg: comment, Resolved: comment}, it, parityRefAsHref, nil)
	if got := strings.Join(parityBitClasses(reply.Meta, len(f.MetaRow.Bits)), ","); got != want {
		t.Errorf("reply meta bits = %q, want %q", got, want)
	}
	if reply.Meta[2].Href != "../i/"+msg.Short+".html" {
		t.Errorf("reply hash href = %q, want the page of its root, which carries the reply", reply.Meta[2].Href)
	}
}

// TestParityEditedMetaRow asserts an edited item carries the marker as a bit
// after the hash, on its item page and on its list row alike.
func TestParityEditedMetaRow(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.MetaRow.EditedBits) == 0 || len(f.MetaRow.PageEditedBits) == 0 {
		t.Fatal("no edited meta row case in parity fixtures")
	}
	header := &protocol.Header{Ext: "pm", Fields: map[string]string{"type": "issue"}}
	msg := &sitePageMsg{Ext: "pm", SHA: strings.Repeat("c", 40), Short: strings.Repeat("c", 12), Message: "An issue", TS: 1700000000, Header: header}
	edit := &sitePageMsg{Ext: "pm", SHA: strings.Repeat("d", 40), Short: strings.Repeat("d", 12), Message: "An issue, edited", TS: 1700003600, Author: "Bob", Email: "bob@example.com", Header: header}
	it := &sitePageItem{Msg: msg, Resolved: edit, Edited: true}
	for name, c := range map[string]struct{ bits, want []string }{
		"item page": {parityBitClasses(siteItemPageMeta(it), len(f.MetaRow.PageEditedBits)), f.MetaRow.PageEditedBits},
		"list row":  {parityBitClasses(buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil).Meta, len(f.MetaRow.EditedBits)), f.MetaRow.EditedBits},
	} {
		if got, want := strings.Join(c.bits, ","), strings.Join(c.want, ","); got != want {
			t.Errorf("%s meta bits = %q, want %q", name, got, want)
		}
	}
	bit := sitePageEditedBit(it)
	if bit.Text != "edited by Bob" || bit.Title != sitePagePreciseTime(edit.TS) {
		t.Errorf("edited bit = %+v, want the editor's name and the edit's precise time", bit)
	}
}

// TestParityDefaultTitle asserts an unconfigured site takes the bucket name the
// app's own repoTitle derives, against the fixture unit_parity.js also asserts.
func TestParityDefaultTitle(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.DefaultTitles) == 0 {
		t.Fatal("no default title cases in parity fixtures")
	}
	for _, c := range f.DefaultTitles {
		t.Run(c.Name, func(t *testing.T) {
			if got := sitePageDefaultTitle(c.Base); got != c.ExpectTitle {
				t.Errorf("default title = %q, want %q", got, c.ExpectTitle)
			}
			if got := sitePageSiteFor(SiteCustomization{}, c.Base).Title; got != c.ExpectTitle {
				t.Errorf("stamped site title = %q, want %q", got, c.ExpectTitle)
			}
		})
	}
	if got := sitePageSiteFor(SiteCustomization{Title: "Thread Demo"}, "https://example.com/thread-demo/").Title; got != "Thread Demo" {
		t.Errorf("configured site title = %q, want the configured value", got)
	}
}

// TestParityListEmpty pins every list page's empty sentence to the fixture the
// app's LIST_EMPTY is checked against (unit_parity.js), and renders one.
func TestParityListEmpty(t *testing.T) {
	f := loadParityFixtures(t)
	lists := append(append([]sitePageList(nil), sitePageLists...), siteCommitsList)
	for _, list := range lists {
		tab := strings.TrimPrefix(list.Route, "/")
		if want, ok := f.ListEmpty[tab]; !ok || want != sitePageEmptyText(list) {
			t.Errorf("%s: empty %q, fixture %q", tab, sitePageEmptyText(list), want)
		}
	}
	d := siteChainedListPage(sitePageLists[0], nil, nil, 0, 0)
	d.Chrome = sitePageChrome{Title: "t", Base: "../"}
	page, err := renderSitePage("list", d)
	if err != nil {
		t.Fatalf("render list page: %v", err)
	}
	want := `<p class="empty">No issues in this repository.</p>`
	if !strings.Contains(string(page), want) {
		t.Errorf("an empty list page carries %s", want)
	}
}

// TestParityRowGlyph asserts a row's type glyph takes its class and title from
// the item's type, the extension default standing in for a header that names
// none, against the fixture unit_render_cards.js also asserts.
func TestParityRowGlyph(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RowGlyphs) == 0 {
		t.Fatal("no row glyph cases in parity fixtures")
	}
	for _, c := range f.RowGlyphs {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: c.Ext, SHA: strings.Repeat("f", 40), Short: strings.Repeat("f", 12), Subject: "A row", Message: "A row"}
			if c.Header != nil {
				msg.Header = &protocol.Header{Ext: c.Ext, Fields: c.Header}
			}
			row := buildSiteListEntry(&sitePageItem{Msg: msg, Resolved: msg}, nil, nil, siteEntryCounts{}, nil)
			if row.GlyphClass != c.ExpectClass || (row.Glyph == "") != (c.ExpectClass == "") {
				t.Errorf("glyph %q class = %q, want class %q", row.Glyph, row.GlyphClass, c.ExpectClass)
			}
			if row.GlyphTitle != c.ExpectTitle {
				t.Errorf("glyph title = %q, want %q", row.GlyphTitle, c.ExpectTitle)
			}
		})
	}
}

// TestTypeGlyph_parity asserts the glyph of each type and state of the one Go table, as the TUI and the site pages show it, against the fixture unit_parity.js also asserts.
func TestTypeGlyph_parity(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.TypeGlyphs) == 0 {
		t.Fatal("no type glyph cases in parity fixtures")
	}
	for _, c := range f.TypeGlyphs {
		if got := protocol.TypeGlyph(c.Type, c.State); got != c.Glyph {
			t.Errorf("protocol.TypeGlyph(%q, %q) = %q, want %q", c.Type, c.State, got, c.Glyph)
		}
		if got, _ := sitePageGlyph(c.Type, c.State); got != c.Glyph {
			t.Errorf("sitePageGlyph(%q, %q) = %q, want %q", c.Type, c.State, got, c.Glyph)
		}
	}
}

// TestParityReleaseRow asserts a release row counts its assets as the last chip
// of its chip row, off its author line, against the fixture unit_parity.js also asserts.
func TestParityReleaseRow(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ReleaseRows) == 0 {
		t.Fatal("no release row cases in parity fixtures")
	}
	for _, c := range f.ReleaseRows {
		t.Run(c.Name, func(t *testing.T) {
			if got := siteReleaseAssetLabel(c.Artifacts); got != c.ExpectLabel {
				t.Errorf("asset label = %q, want %q", got, c.ExpectLabel)
			}
			fields := map[string]string{"type": "release", "tag": "v1.0", "artifacts": c.Artifacts}
			msg := &sitePageMsg{Ext: "release", SHA: strings.Repeat("e", 40), Short: strings.Repeat("e", 12), Message: "v1.0", TS: 1700000000, Header: &protocol.Header{Ext: "release", Fields: fields}}
			row := buildSiteListEntry(&sitePageItem{Msg: msg, Resolved: msg}, nil, nil, siteEntryCounts{}, nil)
			var bits []string
			for _, b := range row.Meta {
				bits = append(bits, b.Class+"|"+b.Text)
			}
			want := []string{"author|unknown", "reltime|" + sitePageDate(msg.TS), "hash|" + msg.Short}
			if strings.Join(bits, ",") != strings.Join(want, ",") {
				t.Errorf("release row meta = %v, want %v", bits, want)
			}
			last := ""
			if len(row.Chips) > 0 {
				last = row.Chips[len(row.Chips)-1].Label
			}
			if last != c.ExpectLabel {
				t.Errorf("release row last chip = %q, want %q", last, c.ExpectLabel)
			}
		})
	}
}

// paritySlotRe matches a rendered card slot, which is a span or an anchor opening with a class.
var paritySlotRe = regexp.MustCompile(`<(?:span|a) class="([a-z-]+)`)

// parityCardSlots names a rendered card head's slots in order, the form both halves compare.
func parityCardSlots(head string) []string {
	found := paritySlotRe.FindAllStringSubmatch(head, -1)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, m[1])
	}
	return out
}

// parityCardMarker asserts the author line ends on the worded state or marker, or carries none.
func parityCardMarker(t *testing.T, card string, c parityCardSkeletonCase) {
	t.Helper()
	if c.ExpectMarker == "" {
		if strings.Contains(card, `class="marker"`) {
			t.Errorf("want no marker on the author line: %s", card)
		}
		return
	}
	if !strings.Contains(card, ` · <span class="marker">`+c.ExpectMarker+"</span></span>") {
		t.Errorf("want the author line to end on %q: %s", c.ExpectMarker, card)
	}
}

// parityHeadedCard asserts a headed row's parts are in the fixture's order, the head holding its slots in order.
func parityHeadedCard(t *testing.T, card string, c parityCardSkeletonCase, parts []string) {
	t.Helper()
	open := strings.Index(card, `<div class="card-head">`)
	end := strings.Index(card[max(open, 0):], "</div>") + open
	if open < 0 || end < open {
		t.Fatalf("no card head in %s", card)
	}
	if got := parityCardSlots(card[open:end]); strings.Join(got, ",") != strings.Join(c.ExpectHead, ",") {
		t.Errorf("head slots = %v, want %v", got, c.ExpectHead)
	}
	prev, prevPart := -1, ""
	for _, part := range parts {
		at := strings.Index(card, `class="`+part)
		if at < 0 {
			continue
		}
		if at < prev {
			t.Errorf("%s comes before %s", part, prevPart)
		}
		prev, prevPart = at, part
	}
}

// parityBodyOnlyCard asserts a body-only row takes no head, leads with the avatar, the glyph and the author line, and stands on its first line.
func parityBodyOnlyCard(t *testing.T, card string, c parityCardSkeletonCase, parts []string) {
	t.Helper()
	if strings.Contains(card, `class="card-head"`) {
		t.Errorf("a body-only row carries a card head: %s", card)
	}
	want := parts[:3]
	got := parityCardSlots(card)
	if len(got) < len(want) || strings.Join(got[:len(want)], ",") != strings.Join(want, ",") {
		t.Errorf("row slots = %v, want them to lead with %v", got, want)
	}
	last := parts[len(parts)-1]
	meta := strings.Index(card, `<span class="`+parts[2]+`">`)
	body := strings.Index(card, `<div class="`+last+`">`+c.FirstLine+`</div>`)
	if meta < 0 || body < meta {
		t.Errorf("want the meta row then the %s carrying %q: %s", last, c.FirstLine, card)
	}
	if chips := strings.Index(card, `class="`+parts[3]); chips >= 0 && (chips < meta || chips > body) {
		t.Errorf("want the %s between the meta row and the %s: %s", parts[3], last, card)
	}
}

// TestParityCardSkeleton asserts a list row's markup is the one card shape
// unit_parity.js asserts on the app's own card: the glyph, the author line
// ending on its worded state, then the head's slots in order, or no head at
// all on a body-only type.
func TestParityCardSkeleton(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.CardSkeleton.Cases) == 0 {
		t.Fatal("no card skeleton cases in parity fixtures")
	}
	for _, c := range f.CardSkeleton.Cases {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{
				Ext: c.Ext, SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: c.FirstLine,
				Header: &protocol.Header{Ext: c.Ext, Fields: c.Header},
			}
			if len(c.ExpectHead) == 0 {
				msg.Text = c.FirstLine // a body-only row reads its index text
			}
			it := &sitePageItem{Msg: msg, Resolved: msg, Retracted: c.Header["retracted"] == "true"}
			entry := buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil)
			page, err := renderSitePage("entries", []sitePageListEntry{entry})
			if err != nil {
				t.Fatalf("render entries: %v", err)
			}
			parityCardMarker(t, string(page), c)
			if len(c.ExpectHead) == 0 {
				parityBodyOnlyCard(t, string(page), c, f.CardSkeleton.BodyOnlyParts)
				return
			}
			parityHeadedCard(t, string(page), c, f.CardSkeleton.Parts)
			if c.ExpectExcerpt != "" && !strings.Contains(string(page), `<div class="excerpt"><div class="body body-clamp">`+c.ExpectExcerpt+`</div></div>`) {
				t.Errorf("want the excerpt %q after the title: %s", c.ExpectExcerpt, page)
			}
		})
	}
}

// TestParityAvatar asserts the page layer gives each author of the fixture the
// hue class and the initials unit_parity.js asserts on the app's own avatar,
// and that a list row and a reply card carry it before the glyph.
func TestParityAvatar(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.Avatars) == 0 {
		t.Fatal("no avatar cases in parity fixtures")
	}
	for _, c := range f.Avatars {
		t.Run(c.Name, func(t *testing.T) {
			a := sitePageAvatar(c.Author, c.Email, nil)
			if a.Class != c.ExpectClass || a.Initials != c.ExpectInitials || a.Title != sitePageAuthorLabel(c.Author, c.Email) {
				t.Errorf("avatar = %+v, want class %q, initials %q", *a, c.ExpectClass, c.ExpectInitials)
			}
		})
	}
	msg := &sitePageMsg{Ext: "pm", SHA: strings.Repeat("b", 40), Short: strings.Repeat("b", 12), Author: "Ada Lovelace", Email: "ada@example.com", Message: "An issue", Header: &protocol.Header{Ext: "pm", Fields: map[string]string{"type": "issue"}}}
	it := &sitePageItem{Msg: msg, Resolved: msg}
	lead := `<span class="avatar av-6" title="Ada Lovelace">AL</span><span class="type-glyph`
	row, err := renderSitePage("entries", []sitePageListEntry{buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(row), `<article class="card">`+lead) {
		t.Errorf("a list row leads with the avatar, then the glyph: %s", row)
	}
	comment := &sitePageMsg{Ext: "social", SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Author: "Ada Lovelace", Email: "ada@example.com", Message: "A comment", Header: &protocol.Header{Ext: "social", Fields: map[string]string{"type": "comment"}}}
	feedback := &sitePageMsg{Ext: "review", SHA: strings.Repeat("c", 40), Short: strings.Repeat("c", 12), Author: "Ada Lovelace", Email: "ada@example.com", Message: "Looks right", Header: &protocol.Header{Ext: "review", Fields: map[string]string{"type": "feedback"}}}
	if reply := buildSiteReply(&sitePageItem{Msg: comment, Resolved: comment}, it, parityRefAsHref, nil); reply.Avatar == nil || *reply.Avatar != *sitePageAvatar("Ada Lovelace", "ada@example.com", nil) {
		t.Errorf("a comment reply carries the author's avatar: %+v", reply.Avatar)
	}
	if reply := buildSiteReply(&sitePageItem{Msg: feedback, Resolved: feedback}, it, parityRefAsHref, nil); reply.Avatar != nil {
		t.Errorf("a feedback reply keeps its look and carries no avatar: %+v", reply.Avatar)
	}
	if len(f.AvatarKeys) == 0 {
		t.Fatal("no avatarKeys cases in parity fixtures")
	}
	for _, c := range f.AvatarKeys {
		if got := AvatarKey(c.Email); got != c.Expect {
			t.Errorf("%s: avatar key = %q, want %q", c.Name, got, c.Expect)
		}
	}
	client, bucket := testClient(t)
	bucket.Seed(AvatarManifestKey, []byte(`{"v":1,"keys":["`+AvatarKey("ada@example.com")+`"]}`))
	site, err := sitePageSiteWithAvatars(client, "", SiteCustomization{}, "https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	src := "https://example.com/" + AvatarsDir + AvatarKey("ada@example.com")
	for _, c := range []struct{ name, email, want string }{
		{"a key in the manifest gives the picture, its src joined to the base", "Ada@Example.com", `<span class="avatar av-6" title="Ada Lovelace"><img src="` + src + `" alt="AL" loading="lazy"></span>`},
		{"a key not in the manifest keeps the initials", "eve@example.com", `title="Ada Lovelace">AL</span>`},
	} {
		page, err := renderSitePage("avatar", struct{ Avatar *siteAvatar }{sitePageAvatar("Ada Lovelace", c.email, site.Avatars)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), c.want) {
			t.Errorf("%s: %s", c.name, page)
		}
	}
	if a := buildSiteListEntry(it, nil, nil, siteEntryCounts{}, site.Avatars).Avatar; a.Image != src || a.Class != "av-6" || a.Title != "Ada Lovelace" {
		t.Errorf("a list row of an author in the manifest carries the picture in the same circle: %+v", *a)
	}
}

// TestParityHomeRows asserts the front page's row count against the fixture unit_parity.js also asserts.
func TestParityHomeRows(t *testing.T) {
	if f := loadParityFixtures(t); f.HomeRows.Limit != sitePagesHomeRows {
		t.Errorf("home rows = %d, fixture %d", sitePagesHomeRows, f.HomeRows.Limit)
	}
}

// TestParityItemCounts asserts the manifest's open counts against the fixture unit_parity.js renders through the app's own list views.
func TestParityItemCounts(t *testing.T) {
	f := loadParityFixtures(t)
	roots := map[string][]*sitePageItem{}
	for i, c := range f.ItemCounts.Items {
		fields := map[string]string{}
		for k, v := range map[string]string{"type": c.Type, "state": c.State, "origin-url": c.Origin} {
			if v != "" {
				fields[k] = v
			}
		}
		sha := fmt.Sprintf("%040d", i)
		msg := &sitePageMsg{Ext: c.Ext, SHA: sha, Short: sha[:12], Message: c.Subject, TS: c.TS, Header: &protocol.Header{Ext: c.Ext, Fields: fields}}
		roots[c.Ext] = append(roots[c.Ext], &sitePageItem{Msg: msg, Resolved: msg, Retracted: c.Retracted})
	}
	if got := siteItemCounts(roots); !maps.Equal(got, f.ItemCounts.Expect) {
		t.Errorf("item counts = %v, want %v", got, f.ItemCounts.Expect)
	}
}

// parityAdoptedMsg indexes a fixture message as the page layer reads it back: through its metadata entry.
func parityAdoptedMsg(f parityAdopted, message string) *sitePageMsg {
	sha := strings.Repeat("a", 40)
	e := metaOf(walkedItem{SHA: sha, Author: f.Committer, Email: f.CommitterEmail, TS: 1750000000, Header: extractHeaderLine(message), Message: message})
	return &sitePageMsg{Ext: "pm", SHA: sha, Short: sha[:12], Author: e.Author, Email: e.Email, TS: e.TS, Subject: e.Subject,
		Header: protocol.ParseHeader(e.Header), AdoptedAuthor: e.AdoptedAuthor, AdoptedEmail: e.AdoptedEmail, AdoptedTime: e.AdoptedTime}
}

// TestParityAdopted asserts an adopted copy indexes and renders under its original author and time with the adopted-from bit, against the fixture unit_parity.js also asserts.
func TestParityAdopted(t *testing.T) {
	f := loadParityFixtures(t).Adopted
	msg := parityAdoptedMsg(f, f.Message)
	if got := [3]string{msg.AdoptedAuthor, msg.AdoptedEmail, msg.AdoptedTime}; got != [3]string{f.ExpectEntry.AdoptedAuthor, f.ExpectEntry.AdoptedEmail, f.ExpectEntry.AdoptedTime} {
		t.Errorf("index entry adopted fields = %q, want %+v", got, f.ExpectEntry)
	}
	entry, err := json.Marshal(metaOf(walkedItem{SHA: msg.SHA, Header: extractHeaderLine(f.Message), Message: f.Message}))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"adoptedAuthor":`, `"adoptedEmail":`, `"adoptedTime":`} {
		if !strings.Contains(string(entry), key) {
			t.Errorf("index entry %s lacks %s, the key the app reads", entry, key)
		}
	}
	plain := sitePageMsg{Ext: "pm", SHA: strings.Repeat("c", 40), Short: strings.Repeat("c", 12), TS: f.PlainIssueTime, Header: protocol.ParseHeader(`GitMsg: ext="pm"; type="issue"; v="0.1.0"`)}
	if roots := buildSitePageThreads(map[string][]sitePageMsg{"pm": {*msg, plain}}); len(roots["pm"]) != 2 || roots["pm"][0].Msg.SHA != plain.SHA {
		t.Errorf("list order puts the adopted copy first, want it below the plain issue by its original time")
	}
	meta := siteRowMeta(&sitePageItem{Msg: msg, Resolved: msg}, "../i/"+msg.Short+".html")
	if got := strings.Join(parityBitClasses(meta, len(meta)), ","); got != strings.Join(f.ExpectBits, ",") {
		t.Errorf("row bits = %q, want %q", got, strings.Join(f.ExpectBits, ","))
	}
	if meta[0].Text != f.ExpectAuthor {
		t.Errorf("row author = %q, want %q", meta[0].Text, f.ExpectAuthor)
	}
	if last := meta[len(meta)-1]; last.Text != f.ExpectAdopted || last.Href != f.ExpectHref {
		t.Errorf("adopted bit = %+v, want %q linking %q", last, f.ExpectAdopted, f.ExpectHref)
	}
}

// TestParityReleaseNotes asserts the page layer splits a release body into the
// blocks the app's own itemBodyBlocks yields (unit_parity.js).
func TestParityReleaseNotes(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ReleaseNotes) == 0 {
		t.Fatal("no release note cases in parity fixtures")
	}
	for _, c := range f.ReleaseNotes {
		t.Run(c.Name, func(t *testing.T) {
			blocks := sitePageBodyBlocks(c.Body, true, parityRefAsHref)
			if len(blocks) != len(c.Expect) {
				t.Fatalf("%d blocks, want %d", len(blocks), len(c.Expect))
			}
			for i, want := range c.Expect {
				if got := strings.Join(parityLineTexts(blocks[i].Lines), "\n"); got != strings.Join(want.Lines, "\n") {
					t.Errorf("block %d lines = %q, want %q", i, got, strings.Join(want.Lines, "\n"))
				}
				if len(blocks[i].Notes) != len(want.Notes) {
					t.Fatalf("block %d has %d rows, want %d", i, len(blocks[i].Notes), len(want.Notes))
				}
				for j, row := range want.Notes {
					if blocks[i].Notes[j].Hash != row.Hash || blocks[i].Notes[j].Text != row.Text {
						t.Errorf("block %d row %d = %q %q, want %q %q", i, j, blocks[i].Notes[j].Hash, blocks[i].Notes[j].Text, row.Hash, row.Text)
					}
				}
			}
		})
	}
}

// TestParityReleaseAssets asserts the page layer builds the asset rows the
// app's own releaseAssets yields, link for link (unit_parity.js).
func TestParityReleaseAssets(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ReleaseAssets) == 0 {
		t.Fatal("no release asset cases in parity fixtures")
	}
	for _, c := range f.ReleaseAssets {
		t.Run(c.Name, func(t *testing.T) {
			fields := map[string]string{"type": "release"}
			for k, v := range c.Header {
				fields[k] = v
			}
			msg := &sitePageMsg{Ext: "release", Header: &protocol.Header{Ext: "release", Fields: fields}}
			assets := buildSiteReleaseAssets(&sitePageItem{Msg: msg, Resolved: msg})
			if assets == nil {
				t.Fatal("no asset block")
			}
			assertParityAssetRows(t, "artifact", assets.Artifacts, c.ExpectArtifacts)
			assertParityAssetRows(t, "extra", assets.Extra, c.ExpectExtra)
			if assets.SignedBy != c.ExpectSignedBy {
				t.Errorf("signed-by = %q, want %q", assets.SignedBy, c.ExpectSignedBy)
			}
		})
	}
}

// assertParityAssetRows compares one asset list against its fixture rows.
func assertParityAssetRows(t *testing.T, kind string, got []sitePageAsset, want []parityAssetRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d %s rows, want %d", len(got), kind, len(want))
	}
	for i := range want {
		if got[i].Name != want[i].Name || got[i].Href != want[i].Href || got[i].Chip != want[i].Chip {
			t.Errorf("%s row %d = %+v, want %+v", kind, i, got[i], want[i])
		}
	}
}

// TestParityMarkdownPaths asserts the page layer renders as prose the same
// paths the app's own isMarkdownPath accepts (unit_parity.js).
func TestParityMarkdownPaths(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.MarkdownPaths) == 0 {
		t.Fatal("no markdown path cases in parity fixtures")
	}
	for _, c := range f.MarkdownPaths {
		t.Run(c.Name, func(t *testing.T) {
			if markdown, _ := siteFileIsDocument(c.Path); markdown != c.ExpectProse {
				t.Errorf("%s renders as prose = %v, want %v", c.Path, markdown, c.ExpectProse)
			}
		})
	}
}

// TestParityMDXStrip asserts siteFileStripMDX drops the lines the app's own
// stripMDX drops, against the fixture unit_parity.js also asserts.
func TestParityMDXStrip(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.MDXStrip) == 0 {
		t.Fatal("no mdx strip cases in parity fixtures")
	}
	for _, c := range f.MDXStrip {
		t.Run(c.Name, func(t *testing.T) {
			if got := siteFileStripMDX(c.Source); got != c.Expect {
				t.Errorf("siteFileStripMDX = %q, want %q", got, c.Expect)
			}
		})
	}
}

// TestParityFrontMatter asserts siteStripFrontMatter drops the YAML block the
// app's own stripFrontMatter drops, against the fixture unit_parity.js asserts.
func TestParityFrontMatter(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.FrontMatter) == 0 {
		t.Fatal("no front matter cases in parity fixtures")
	}
	for _, c := range f.FrontMatter {
		t.Run(c.Name, func(t *testing.T) {
			if got := siteStripFrontMatter(c.Source); got != c.Expect {
				t.Errorf("siteStripFrontMatter = %q, want %q", got, c.Expect)
			}
		})
	}
}

// TestParityLists: a line that continues the text stays in its list item, and each other block ends the list.
func TestParityLists(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.Lists) == 0 {
		t.Fatal("no list cases in parity fixtures")
	}
	attrs := regexp.MustCompile(`<(/?\w+)[^>]*>`)
	boxes := regexp.MustCompile(`</?(?:div|span)>`)
	between := regexp.MustCompile(`\s*(</?(?:ul|ol|li|p|h2|pre|blockquote|hr|table|thead|tbody|tr|th|td)>)\s*`)
	for _, c := range f.Lists {
		t.Run(c.Name, func(t *testing.T) {
			got := attrs.ReplaceAllString(renderSiteMarkdown(c.Source, siteMarkdownContext{}), "<$1>")
			got = between.ReplaceAllString(boxes.ReplaceAllString(got, ""), "$1")
			if got = strings.Join(strings.Fields(got), " "); got != c.Expect {
				t.Errorf("got  %s\nwant %s", got, c.Expect)
			}
		})
	}
}

// TestParityAdmonitions asserts the page layer builds a ::: block as the one
// admonition component the app builds, class for class, against the fixture
// unit_parity.js also asserts, and that a degraded opener stays visible text.
func TestParityAdmonitions(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.Admonitions) == 0 {
		t.Fatal("no admonition cases in parity fixtures")
	}
	for _, c := range f.Admonitions {
		t.Run(c.Name, func(t *testing.T) {
			got := renderSiteMarkdown(c.Source, siteMarkdownContext{})
			if c.ExpectClass == "" {
				if strings.Contains(got, "admonition") {
					t.Errorf("a degraded opener built an admonition:\n%s", got)
				}
			} else {
				if !strings.Contains(got, `<div class="`+c.ExpectClass+`">`+"\n"+`<p class="admonition-title">`+c.ExpectTitle+"</p>\n") {
					t.Errorf("missing the admonition head for %q in:\n%s", c.ExpectClass, got)
				}
			}
			if !strings.Contains(got, c.ExpectBodyHas) {
				t.Errorf("missing body text %q in:\n%s", c.ExpectBodyHas, got)
			}
			assertBalancedHTML(t, got)
		})
	}
}

// TestParityFeedbackCard asserts the feedback card's verdict and anchor chips
// are its chip row, off its author line, against the fixture the app's own half (unit_parity.js) asserts.
func TestParityFeedbackCard(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.FeedbackCards) == 0 {
		t.Fatal("no feedback cases in parity fixtures")
	}
	for _, c := range f.FeedbackCards {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: "review", Header: &protocol.Header{Ext: "review", Fields: c.Header}}
			item := &sitePageItem{Msg: msg, Resolved: msg}
			if got := sitePageFeedbackVerdict(item); got != c.ExpectVerdict {
				t.Errorf("verdict = %q, want %q", got, c.ExpectVerdict)
			}
			if got := sitePageFeedbackAnchor(item); got != c.ExpectAnchor {
				t.Errorf("anchor = %q, want %q", got, c.ExpectAnchor)
			}
			var want []string
			if c.ExpectVerdict != "" {
				want = append(want, strings.ReplaceAll(c.ExpectVerdict, "-", " "))
			}
			if c.ExpectSuggestion {
				want = append(want, "suggestion")
			}
			if c.ExpectAnchor != "" {
				want = append(want, c.ExpectAnchor)
			}
			fields := maps.Clone(c.Header)
			fields["type"] = "feedback"
			typed := &sitePageMsg{Ext: "review", Header: &protocol.Header{Ext: "review", Fields: fields}}
			reply := buildSiteReply(&sitePageItem{Msg: typed, Resolved: typed}, nil, parityRefAsHref, nil)
			var got []string
			for _, chip := range reply.Chips {
				got = append(got, chip.Label)
			}
			if !slices.Equal(got, want) {
				t.Errorf("chip row = %q, want %q", got, want)
			}
			page, err := renderSitePage("item", siteItemPageData{Replies: []sitePageReply{reply}})
			if err != nil {
				t.Fatal(err)
			}
			if meta := regexp.MustCompile(`<span class="meta">[^\n]*</span>\n`).FindString(string(page)); strings.Contains(meta, "chip") {
				t.Errorf("the author line carries a chip: %s", meta)
			}
		})
	}
}

// TestParityFeedbackFileRef asserts the file route a feedback's chip opens through its pull request matches the fixture unit_parity.js asserts.
func TestParityFeedbackFileRef(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.FeedbackFiles) == 0 {
		t.Fatal("no feedback file cases in parity fixtures")
	}
	for _, c := range f.FeedbackFiles {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: "review", Header: &protocol.Header{Ext: "review", Fields: c.Header}}
			prFields := map[string]string{"type": "pull-request"}
			for k, v := range c.PR {
				prFields[k] = v
			}
			prMsg := &sitePageMsg{Ext: "review", Header: &protocol.Header{Ext: "review", Fields: prFields}}
			want := ""
			if c.ExpectRef != "" {
				want = "../index.html" + c.ExpectRef
			}
			if got := sitePageFeedbackFileRef(&sitePageItem{Msg: msg, Resolved: msg}, &sitePageItem{Msg: prMsg, Resolved: prMsg}); got != want {
				t.Errorf("file ref = %q, want %q", got, want)
			}
		})
	}
}

// TestParityFeedbackCardVariant asserts a feedback reply renders as the card
// variant both renderers build, with the verdict on the card and on a chip.
func TestParityFeedbackCardVariant(t *testing.T) {
	fields := map[string]string{"type": "feedback", "review-state": "changes-requested", "file": "notes.txt", "new-line": "2"}
	msg := &sitePageMsg{Ext: "review", Header: &protocol.Header{Ext: "review", Fields: fields}}
	reply := buildSiteReply(&sitePageItem{Msg: msg, Resolved: msg}, nil, parityRefAsHref, nil)
	if reply.Variant != "feedback verdict-changes-requested" {
		t.Errorf("variant = %q, want %q", reply.Variant, "feedback verdict-changes-requested")
	}
	want := []sitePageChip{{Class: "verdict-changes-requested", Label: "changes requested"}, {Label: "notes.txt:2"}}
	if len(reply.Chips) != len(want) {
		t.Fatalf("chips = %v, want %v", reply.Chips, want)
	}
	for i := range want {
		if got := reply.Chips[i]; got.Class != want[i].Class || got.Label != want[i].Label || got.Href != want[i].Href {
			t.Errorf("chip %d = %v, want %v", i, got, want[i])
		}
	}
}

// TestParityReleaseHead asserts the release head's subject and version chip against the fixture unit_parity.js also asserts.
func TestParityReleaseHead(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ReleaseHeads) == 0 {
		t.Fatal("no release head cases in parity fixtures")
	}
	for _, c := range f.ReleaseHeads {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: "release", Header: &protocol.Header{Ext: "release", Fields: c.Header}}
			it := &sitePageItem{Msg: msg, Resolved: msg}
			subject := siteHeadSubject(pageItemType(it), pageItemField(it, "tag"), pageItemField(it, "version"), c.FirstLine)
			if subject != c.ExpectSubject {
				t.Errorf("subject = %q, want %q", subject, c.ExpectSubject)
			}
			chips := siteReleaseVersionChips(it, subject)
			var got string
			if len(chips) == 1 {
				got = chips[0].Label
			} else if len(chips) > 1 {
				t.Fatalf("chips = %v, want at most one", chips)
			}
			if got != c.ExpectVersionChip {
				t.Errorf("version chip = %q, want %q", got, c.ExpectVersionChip)
			}
			if got != "" && strings.Contains(subject, c.Header["version"]) {
				t.Errorf("subject %q already names version %q, so the chip %q repeats it", subject, c.Header["version"], got)
			}
		})
	}
}

// parityChipList formats a head's chips as "class|label" bits, the form both halves compare.
func parityChipList(chips []sitePageChip) []string {
	out := make([]string, 0, len(chips))
	for _, c := range chips {
		out = append(out, c.Class+"|"+c.Label)
	}
	return out
}

// TestParityDetailHead asserts every detail type's head subject and chips against the fixture unit_parity.js also asserts.
func TestParityDetailHead(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.DetailHeads) == 0 {
		t.Fatal("no detail head cases in parity fixtures")
	}
	for _, c := range f.DetailHeads {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: c.Ext, Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
			it := &sitePageItem{Msg: msg, Resolved: msg, Retracted: c.Retracted}
			subject := siteHeadSubject(pageItemType(it), pageItemField(it, "tag"), pageItemField(it, "version"), c.FirstLine)
			if subject != c.ExpectSubject {
				t.Errorf("subject = %q, want %q", subject, c.ExpectSubject)
			}
			want := make([]string, 0, len(c.ExpectChips))
			for _, chip := range c.ExpectChips {
				want = append(want, chip.Class+"|"+chip.Label)
			}
			got := parityChipList(siteHeadChips(it, subject))
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("chips = %v, want %v", got, want)
			}
			wantHref := ""
			if c.ExpectHref != "" {
				wantHref = "../index.html" + c.ExpectHref
			}
			if href := siteHeadingHref(it, subject); href != wantHref {
				t.Errorf("heading href = %q, want %q", href, wantHref)
			}
		})
	}
}

// TestParityRowHead asserts every row type's head subject and chips against the fixture unit_parity.js also asserts.
func TestParityRowHead(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RowHeads) == 0 {
		t.Fatal("no row head cases in parity fixtures")
	}
	for _, c := range f.RowHeads {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: c.Ext, Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
			it := &sitePageItem{Msg: msg, Resolved: msg, Retracted: c.Retracted}
			subject := siteHeadSubject(pageItemType(it), pageItemField(it, "tag"), pageItemField(it, "version"), c.FirstLine)
			if subject != c.ExpectSubject {
				t.Errorf("subject = %q, want %q", subject, c.ExpectSubject)
			}
			want := make([]string, 0, len(c.ExpectChips))
			for _, chip := range c.ExpectChips {
				want = append(want, chip.Class+"|"+chip.Label)
			}
			got := parityChipList(siteRowChips(it, subject))
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("chips = %v, want %v", got, want)
			}
		})
	}
}

// parityChipStrings formats fixture chips as "class|label" bits, the form of parityChipList.
func parityChipStrings(chips []parityChip) []string {
	out := make([]string, 0, len(chips))
	for _, c := range chips {
		out = append(out, c.Class+"|"+c.Label)
	}
	return out
}

// TestParityHeadSlots asserts sitePageHeadChips and siteRowHeadChips split the head chips into the meta line and the chip row as pageHeadChips and rowHeadChips do in unit_parity.js.
func TestParityHeadSlots(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.PageHeadSlots) == 0 || len(f.RowHeadSlots) == 0 {
		t.Fatal("no head slot cases in parity fixtures")
	}
	item := func(c parityHeadSlotsCase) *sitePageItem {
		msg := &sitePageMsg{Ext: c.Ext, Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
		return &sitePageItem{Msg: msg, Resolved: msg, Retracted: c.Retracted}
	}
	check := func(t *testing.T, c parityHeadSlotsCase, meta, row []sitePageChip) {
		if got, want := parityChipList(meta), parityChipStrings(c.ExpectMeta); !slices.Equal(got, want) {
			t.Errorf("meta line chips = %v, want %v", got, want)
		}
		if got, want := parityChipList(row), parityChipStrings(c.ExpectRow); !slices.Equal(got, want) {
			t.Errorf("chip row chips = %v, want %v", got, want)
		}
	}
	for _, c := range f.PageHeadSlots {
		t.Run("page/"+c.Name, func(t *testing.T) {
			pills, identity := sitePageHeadChips(item(c), c.Head)
			check(t, c, pills, identity)
		})
	}
	for _, c := range f.RowHeadSlots {
		t.Run("row/"+c.Name, func(t *testing.T) {
			lead, tail := siteRowHeadChips(item(c), c.Head)
			var meta []sitePageChip
			if lead != nil {
				meta = []sitePageChip{*lead}
			}
			check(t, c, meta, tail)
		})
	}
}

// TestParityLinkRefDefs asserts siteStripLinkRefDefs gives the text that stripLinkRefDefs gives in unit_parity.js.
func TestParityLinkRefDefs(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.LinkRefDefs) == 0 {
		t.Fatal("no link reference definition cases in parity fixtures")
	}
	for _, c := range f.LinkRefDefs {
		if got := siteStripLinkRefDefs(c.Content); got != c.Expect {
			t.Errorf("%s: siteStripLinkRefDefs(%q) = %q, want %q", c.Name, c.Content, got, c.Expect)
		}
	}
}

// TestParityFaviconHref asserts the sidebar icon of sitePageIcons, which reads NormalizeSiteImage, is the href that siteFaviconHref gives in unit_parity.js.
func TestParityFaviconHref(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.FaviconHrefs) == 0 {
		t.Fatal("no favicon href cases in parity fixtures")
	}
	for _, c := range f.FaviconHrefs {
		if _, got := sitePageIcons(c.Favicon, c.Base); string(got) != c.Expect {
			t.Errorf("%s: sitePageIcons(%q, %q) = %q, want %q", c.Name, c.Favicon, c.Base, got, c.Expect)
		}
	}
}

// TestParityItemPages asserts that a message is a root of buildSitePageThreads, which gets a page, when hasItemPage in unit_parity.js says it has one.
func TestParityItemPages(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ItemPages) == 0 {
		t.Fatal("no item page cases in parity fixtures")
	}
	for _, c := range f.ItemPages {
		msg := sitePageMsg{Ext: c.Ext, SHA: strings.Repeat("c", 40), Short: strings.Repeat("c", 12), Header: &protocol.Header{Ext: c.Ext, Fields: c.Fields}}
		roots := buildSitePageThreads(map[string][]sitePageMsg{c.Ext: {msg}})
		if got := len(roots[c.Ext]) == 1; got != c.Expect {
			t.Errorf("%s: has a page = %v, want %v", c.Name, got, c.Expect)
		}
	}
}

// parityIdentCommit returns the raw body of a commit with each author line of a case.
func parityIdentCommit(lines []string) string {
	body := "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n"
	for _, line := range lines {
		body += "author " + line + "\n"
	}
	return body + "committer C <c@c.example> 1700000001 +0000\n\nmsg\n"
}

// TestParityAuthorIdent asserts the page reader of a raw commit gives the name, the email and the time of the fixtures that unit_parity.js asserts for the app, and that git log gives the same for each case.
func TestParityAuthorIdent(t *testing.T) {
	cases := loadParityFixtures(t).AuthorIdents
	if len(cases) == 0 {
		t.Fatal("no author ident cases in parity fixtures")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	for _, c := range cases {
		got, err := parseBucketCommit(strings.Repeat("a", 40), []byte(parityIdentCommit(c.Lines)))
		if err != nil {
			t.Fatal(err)
		}
		if got.item.Author != c.ExpectName || got.item.Email != c.ExpectEmail || got.item.TS != c.ExpectTime {
			t.Errorf("%s: parseBucketCommit = %q %q %d, want %q %q %d", c.Name, got.item.Author, got.item.Email, got.item.TS, c.ExpectName, c.ExpectEmail, c.ExpectTime)
		}
		hash := exec.Command("git", "-C", repo, "hash-object", "-t", "commit", "-w", "--literally", "--stdin")
		hash.Stdin = strings.NewReader(parityIdentCommit(c.Lines))
		sha, err := hash.Output()
		if err != nil {
			t.Fatalf("%s: hash-object: %v", c.Name, err)
		}
		out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%an%x00%ae%x00%at", strings.TrimSpace(string(sha))).Output()
		if err != nil {
			t.Fatalf("%s: git log: %v", c.Name, err)
		}
		want := fmt.Sprintf("%s\x00%s\x00%d", c.ExpectName, c.ExpectEmail, c.ExpectTime)
		if c.ExpectTime == 0 {
			want = c.ExpectName + "\x00" + c.ExpectEmail + "\x00"
		}
		if got := strings.TrimSuffix(string(out), "\n"); got != want {
			t.Errorf("%s: git log gives %q, the fixture %q", c.Name, got, want)
		}
	}
}

// TestParityAuthorLabel asserts the page gives the label and the adopted bit of the fixtures that unit_parity.js asserts for the app, with no verified glyph.
func TestParityAuthorLabel(t *testing.T) {
	f := loadParityFixtures(t).AuthorLabels
	if len(f.Labels) == 0 || len(f.Adopted) == 0 {
		t.Fatal("no author label cases in parity fixtures")
	}
	for _, c := range f.Labels {
		if got := sitePageAuthorLabel(c.Author, c.Email); got != c.ExpectLabel {
			t.Errorf("%s: label = %q, want %q", c.Name, got, c.ExpectLabel)
		}
	}
	for _, c := range f.Adopted {
		bit, ok := sitePageAdoptedBit(pagesTestRoot("pm", "a", "Copy", map[string]string{"type": "issue", "adopts": c.Adopts}))
		if !ok || bit.Text != c.ExpectText {
			t.Errorf("%s: adopted bit = %q (%v), want %q", c.Name, bit.Text, ok, c.ExpectText)
		}
	}
}

// TestParityDetailHeadMarkup asserts the rendered detail head is one card head holding the h1 subject alone, and the state chip ends the meta line.
func TestParityDetailHeadMarkup(t *testing.T) {
	fields := map[string]string{"type": "pull-request", "state": "merged"}
	msg := &sitePageMsg{Ext: "review", SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: "Expand notes with more lines", Header: &protocol.Header{Ext: "review", Fields: fields}}
	d := buildSiteItemPage(&sitePageItem{Msg: msg, Resolved: msg}, sitePageLists[1], sitePageSite{URL: "https://example.com/"}, map[string]string{msg.Short: "Expand notes with more lines"}, nil, nil, nil)
	page, err := renderSitePage("item", d)
	if err != nil {
		t.Fatalf("render item page: %v", err)
	}
	for _, want := range []string{
		`<div class="card-head"><h1 class="subject">Expand notes with more lines</h1></div>`,
		`<a class="hash" href="aaaaaaaaaaaa.html">aaaaaaaaaaaa</a> <span class="chip state merged">merged</span></span></div>`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("detail head markup missing:\nwant %s\ngot %s", want, page)
		}
	}
	if strings.Count(string(page), "<h1") != 1 {
		t.Errorf("an item page carries one h1, got %d", strings.Count(string(page), "<h1"))
	}
}

// TestParityReleasePageMarkup asserts a release page renders its commit rows as
// linked definition rows and its artifacts as the app's own asset list.
func TestParityReleasePageMarkup(t *testing.T) {
	fields := map[string]string{
		"type": "release", "tag": "v1.2.0", "artifacts": "gs-linux.tar.gz",
		"checksums": "SHA256SUMS", "artifact-url": "https://dl.example.com/v1.2.0",
	}
	body := "Ship the rewrite\n\nabc1234 Fix the walk\ndef5678 Add a retry budget"
	msg := &sitePageMsg{Ext: "release", SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: body, Header: &protocol.Header{Ext: "release", Fields: fields}}
	d := buildSiteItemPage(&sitePageItem{Msg: msg, Resolved: msg}, sitePageLists[3], sitePageSite{URL: "https://example.com/"}, map[string]string{msg.Short: "v1.2.0"}, nil, nil, nil)
	page, err := renderSitePage("item", d)
	if err != nil {
		t.Fatalf("render item page: %v", err)
	}
	for _, want := range []string{
		`<dl class="release-notes"><dt><a class="hash" href="https://example.com/index.html#commit:abc1234@">abc1234</a></dt><dd>Fix the walk</dd>`,
		`<dt><a class="hash" href="https://example.com/index.html#commit:def5678@">def5678</a></dt><dd>Add a retry budget</dd></dl>`,
		`<div class="assets"><div class="assets-head">Assets</div>`,
		`<a class="asset-row" href="https://dl.example.com/v1.2.0/gs-linux.tar.gz" rel="noopener"><span class="mono selectable">gs-linux.tar.gz</span></a>`,
		`<span class="mono selectable">SHA256SUMS</span><span class="chip chip-ref">⏏ checksums</span>`,
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("release page markup missing:\nwant %s\ngot %s", want, page)
		}
	}
	if strings.Contains(string(page), "<pre>") {
		t.Error("a release page renders no preformatted artifact block")
	}
}

// TestParityRawObjectSplit asserts parseBucketCommit's header/message split
// (gpgsig blocks, CRLF) yields the same pinned subject and header line the JS
// reader's parseCommit derives.
func TestParityRawObjectSplit(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RawObjectCases) == 0 {
		t.Fatal("no raw-object cases in parity fixtures")
	}
	for _, c := range f.RawObjectCases {
		t.Run(c.Name, func(t *testing.T) {
			// parseBucketCommit takes the object body (everything after the
			// "commit <size>\0" loose-object header); the fixture stores that
			// body verbatim as commitText.
			bc, err := parseBucketCommit("0000000000000000000000000000000000000000", []byte(c.CommitText))
			if err != nil {
				t.Fatalf("parseBucketCommit: %v", err)
			}
			if got := subjectOf(bc.item.Message); got != c.ExpectSubject {
				t.Errorf("subjectOf(parsed message) = %q, want %q", got, c.ExpectSubject)
			}
			if bc.item.Header != c.ExpectHeader {
				t.Errorf("parsed header line = %q, want %q", bc.item.Header, c.ExpectHeader)
			}
			if got := extractHeaderLine(bc.item.Message); got != c.ExpectHeader {
				t.Errorf("extractHeaderLine(parsed message) = %q, want %q", got, c.ExpectHeader)
			}
		})
	}
}

// parityClassSlots names the shared slot each class attribute in markup carries, in order, skipping the attributes that carry none.
func parityClassSlots(markup string, shared []string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`class="([^"]+)"`).FindAllStringSubmatch(markup, -1) {
		for _, token := range strings.Fields(m[1]) {
			if slices.Contains(shared, token) {
				out = append(out, token)
			}
		}
	}
	return out
}

// TestParityPRDiff asserts the page layer's Files changed section against the fixture unit_parity.js asserts on the app's own diffSection and prDiffNotice.
func TestParityPRDiff(t *testing.T) {
	f := loadParityFixtures(t).PRDiff
	if f.Head == "" || len(f.Notices) == 0 || len(f.HunkHeads) == 0 {
		t.Fatal("no pull request diff fixture")
	}
	if sitePRDiffHead != f.Head || sitePRDiffFileCap != f.FileCap {
		t.Errorf("head %q and file cap %d, fixture %q and %d", sitePRDiffHead, sitePRDiffFileCap, f.Head, f.FileCap)
	}
	for _, c := range f.HunkHeads {
		if head, _, _, ok := siteHunkHead(c.Line); !ok || head != c.Expect {
			t.Errorf("%s: hunk head = %q, want %q", c.Name, head, c.Expect)
		}
	}
	notices := map[string]string{"noTips": sitePRDiffNoticeNoTips, "mergeUnresolved": sitePRDiffNoticeMergeUnresolved, "tipsUnresolved": sitePRDiffNoticeTipsUnresolved}
	if !maps.Equal(notices, f.Notices) {
		t.Errorf("notices = %v, fixture %v", notices, f.Notices)
	}
	var raw strings.Builder
	for status, letter := range map[string]string{"added": "A", "deleted": "D", "modified": "M"} {
		raw.WriteString(":100644 100644 0000000 1111111 " + letter + "\x00" + status + ".txt\x00")
	}
	d, complete := parseSitePRDiff(bufio.NewReader(strings.NewReader(raw.String() + "\x00")))
	if !complete || len(d.Files) != 3 {
		t.Fatalf("parsed %d files, complete %v", len(d.Files), complete)
	}
	for _, file := range d.Files {
		if want := f.StatusLetters[file.Status]; file.Letter != want || file.Path != file.Status+".txt" {
			t.Errorf("%s: letter %q, path %q, want %q", file.Status, file.Letter, file.Path, want)
		}
	}
	notice, err := renderSitePage("diff", &sitePageDiff{Notice: f.Notices["noTips"]})
	if err != nil {
		t.Fatal(err)
	}
	want := `<div class="diff-section"><div class="` + f.NoticeParts[0] + `"><span class="subject">` + f.Head + `</span></div>` + "\n" + `<div class="` + f.NoticeParts[1] + `">` + f.Notices["noTips"] + `</div>` + "\n</div>\n"
	if string(notice) != want {
		t.Errorf("notice variant:\n%s\nwant\n%s", notice, want)
	}
	row, err := renderSitePage("diff", &sitePageDiff{Count: 1, Files: []sitePageDiffFile{{Status: "added", Letter: "A", Path: "f0.txt", Adds: "1", Dels: "0"}}})
	if err != nil {
		t.Fatal(err)
	}
	head := string(row)[strings.Index(string(row), `<div class="diff-file-head">`):]
	head = head[:strings.Index(head, "</div>")]
	if got := parityClassSlots(head, f.RowSlots); strings.Join(got, ",") != strings.Join(f.RowSlots, ",") {
		t.Errorf("file row slots = %v, want %v", got, f.RowSlots)
	}
	if !strings.Contains(head, `<span class="diff-status s-added">A</span>`) || !strings.Contains(string(row), `<span class="subject">`+f.Head+` (1)</span>`) {
		t.Errorf("file row markup:\n%s", row)
	}
	if len(f.Generated) == 0 {
		t.Fatal("no generated file cases")
	}
	for _, c := range f.Generated {
		if got := siteGeneratedFile(c.Path, c.FirstLine); got != c.Expect {
			t.Errorf("%s: generated = %v, want %v", c.Name, got, c.Expect)
		}
	}
	gen, err := renderSitePage("diff", &sitePageDiff{Count: 1, Files: []sitePageDiffFile{{Status: "modified", Letter: "M", Path: "go.sum", Adds: "2", Dels: "1", Generated: true}}})
	if err != nil {
		t.Fatal(err)
	}
	wantGen := `<details class="diff-file"><summary class="diff-file-head"><span class="diff-status s-modified">M</span><span class="mono diff-path">go.sum</span><span class="chip">` + f.GeneratedLabel + `</span><span class="diff-counts mono"><span class="cnt-add">+2</span><span class="cnt-del">-1</span></span></summary>` + "\n</details>"
	if !strings.Contains(string(gen), wantGen) {
		t.Errorf("generated file markup:\n%s\nwant\n%s", gen, wantGen)
	}
}

// parityHashHrefRe matches the href of a rendered body ref anchor.
var parityHashHrefRe = regexp.MustCompile(`<a class="hash" href="([^"]+)">`)

// TestParityRefTokens asserts protocol.FindRefs, protocol.FindMentions and the page renderer find the refs and mentions unit_parity.js finds through the app's REF_LINK_RE and MENTION_RE.
func TestParityRefTokens(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RefTokens) == 0 {
		t.Fatal("no ref token cases in parity fixtures")
	}
	for _, c := range f.RefTokens {
		t.Run(c.Name, func(t *testing.T) {
			var refs, mentions, rendered []string
			for _, r := range protocol.FindRefs(c.Text) {
				refs = append(refs, r.Ref)
			}
			for _, m := range protocol.FindMentions(c.Text) {
				mentions = append(mentions, m.Email)
			}
			for _, m := range parityHashHrefRe.FindAllStringSubmatch(renderSiteMarkdown(c.Text, siteMarkdownContext{}), -1) {
				rendered = append(rendered, m[1])
			}
			if !slices.Equal(refs, c.ExpectRefs) {
				t.Errorf("FindRefs = %q, want %q", refs, c.ExpectRefs)
			}
			if !slices.Equal(rendered, c.ExpectRefs) {
				t.Errorf("page anchors = %q, want %q", rendered, c.ExpectRefs)
			}
			if !slices.Equal(mentions, c.ExpectMentions) {
				t.Errorf("FindMentions = %q, want %q", mentions, c.ExpectMentions)
			}
		})
	}
}

// parityRefAsHref links a body ref to itself, the href the app gives it.
func parityRefAsHref(ref string) string { return ref }

// parityLineTexts joins the bits of each line back into its text.
func parityLineTexts(lines [][]sitePageBit) []string {
	out := make([]string, 0, len(lines))
	for _, bits := range lines {
		var b strings.Builder
		for _, bit := range bits {
			b.WriteString(bit.Text)
		}
		out = append(out, b.String())
	}
	return out
}

// TestParityPageBodyRefs asserts a page body carries the ref anchors the app's own renderMarkdown builds, as a.hash with the ref as its href and text, and its bare URLs as links; the JS half is in unit_parity.js.
func TestParityPageBodyRefs(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.PageBodyRefs) == 0 {
		t.Fatal("no page body cases in parity fixtures")
	}
	for _, c := range f.PageBodyRefs {
		t.Run(c.Name, func(t *testing.T) {
			var refs, urls []string
			site := sitePageSite{URL: "https://example.com/"}
			paras := sitePageParas(c.Text, sitePageRefHref(site, nil))
			for _, lines := range paras {
				for _, bits := range lines {
					for _, bit := range bits {
						switch {
						case bit.Href == "":
						case bit.Class == "hash":
							ref := strings.TrimPrefix(bit.Href, site.URL+"index.html")
							if bit.Text != ref || bit.Rel != "" {
								t.Errorf("ref anchor = %+v, want the ref as its text and no rel", bit)
							}
							refs = append(refs, ref)
						default:
							if bit.Text != bit.Href || bit.Rel != "nofollow ugc" {
								t.Errorf("url anchor = %+v, want the url as its text with rel nofollow ugc", bit)
							}
							urls = append(urls, bit.Href)
						}
					}
				}
			}
			if !slices.Equal(refs, c.ExpectRefs) {
				t.Errorf("page refs = %q, want %q", refs, c.ExpectRefs)
			}
			if !slices.Equal(urls, c.ExpectURLs) {
				t.Errorf("page urls = %q, want %q", urls, c.ExpectURLs)
			}
			page, err := renderSitePage("paras", paras)
			if err != nil {
				t.Fatal(err)
			}
			var rendered []string
			for _, m := range parityHashHrefRe.FindAllStringSubmatch(string(page), -1) {
				rendered = append(rendered, strings.TrimPrefix(m[1], site.URL+"index.html"))
			}
			if !slices.Equal(rendered, c.ExpectRefs) {
				t.Errorf("rendered anchors = %q, want %q", rendered, c.ExpectRefs)
			}
		})
	}
}

// TestParityRowText asserts the items index writes a body-only entry's first line as unit_parity.js takes it from the app's subjectBody over cleanContent, and writes none for a title type.
func TestParityRowText(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.RowText) == 0 {
		t.Fatal("no row text cases in parity fixtures")
	}
	for _, c := range f.RowText {
		t.Run(c.Name, func(t *testing.T) {
			if got := contentFirstLine(c.Message); got != c.Expect {
				t.Errorf("contentFirstLine = %q, want %q", got, c.Expect)
			}
			entry := metaOf(walkedItem{SHA: strings.Repeat("a", 40), Header: extractHeaderLine(c.Message), Message: c.Message})
			if entry.Text != c.Expect {
				t.Errorf("index text = %q, want %q", entry.Text, c.Expect)
			}
		})
	}
	post := "A post\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\""
	if entry := metaOf(walkedItem{SHA: strings.Repeat("b", 40), Header: extractHeaderLine(post), Message: post}); entry.Text != "" {
		t.Errorf("a post's index entry carries the text %q, want none", entry.Text)
	}
}

// parityRowShape names a row the way unit_parity.js compares it: the key, then each bit with its href and rel, the page's path to the shell dropped.
func parityRowShape(key string, bits []sitePageBit) string {
	parts := make([]string, 0, len(bits))
	for _, b := range bits {
		part := b.Text + "@" + strings.TrimPrefix(b.Href, "../index.html")
		if b.Rel != "" {
			part += "[" + b.Rel + "]"
		}
		parts = append(parts, part)
	}
	return key + "=" + strings.Join(parts, "|")
}

// parityChipShape names a chip the way unit_parity.js compares it: class, text and link, then the text and link of each side of a branch pair.
func parityChipShape(c parityItemChip) string {
	shape := strings.Join([]string{c.Kind, c.Class, c.Word, c.Glyph, c.Text}, "|") + "@" + c.Href
	if c.Rel != "" {
		shape += "[" + c.Rel + "]"
	}
	for _, p := range c.Parts {
		shape += "[" + p.Text + "@" + p.Href + "]"
	}
	return shape
}

// TestParityItemPageMeta asserts an item page lists the definition rows the app's trailerRows builds, with the same keys, order, text and link targets, and the chip row the app's itemChips builds; the JS half is in unit_parity.js.
func TestParityItemPageMeta(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ItemPageMeta) == 0 {
		t.Fatal("no item page meta cases in parity fixtures")
	}
	for _, c := range f.ItemPageMeta {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: c.Ext, SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: "Subject", Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
			rows := siteItemPageRows(&sitePageItem{Msg: msg, Resolved: msg}, nil)
			var got, want []string
			for _, r := range rows {
				got = append(got, parityRowShape(r.Key, r.Bits))
			}
			for _, r := range c.ExpectRows {
				bits := make([]sitePageBit, 0, len(r.Bits))
				for _, b := range r.Bits {
					bits = append(bits, sitePageBit{Text: b.Text, Href: b.Href, Rel: b.Rel})
				}
				want = append(want, parityRowShape(r.Key, bits))
			}
			if !slices.Equal(got, want) {
				t.Errorf("rows = %q, want %q", got, want)
			}
			var gotChips, wantChips []string
			for _, chip := range siteItemChips(&sitePageItem{Msg: msg, Resolved: msg}, nil, nil, "", 0) {
				parts := make([]parityRowBit, 0, len(chip.Parts))
				for _, p := range chip.Parts {
					parts = append(parts, parityRowBit{Text: p.Text, Href: strings.TrimPrefix(p.Href, "../index.html")})
				}
				gotChips = append(gotChips, parityChipShape(parityItemChip{Kind: chip.Kind, Class: chip.Class, Word: chip.Word, Glyph: chip.Icon, Text: chip.Label, Href: strings.TrimPrefix(chip.Href, "../index.html"), Rel: chip.Rel, Parts: parts}))
			}
			for _, chip := range c.ExpectChips {
				wantChips = append(wantChips, parityChipShape(chip))
			}
			if !slices.Equal(gotChips, wantChips) {
				t.Errorf("chips = %q, want %q", gotChips, wantChips)
			}
			page, err := renderSitePage("rows", rows)
			if err != nil {
				t.Fatal(err)
			}
			var keys []string
			for _, m := range regexp.MustCompile(`<dt>([^<]*)</dt>`).FindAllStringSubmatch(string(page), -1) {
				keys = append(keys, m[1])
			}
			if len(rows) > 0 && (!strings.HasPrefix(string(page), "<dl><dt>") || len(keys) != len(rows)) {
				t.Errorf("rows markup is one dl of dt and dd pairs:\n%s", page)
			}
		})
	}
}

// TestParityTreeIcons pins the icon key and the hue class of a root entry of the
// home section to the fixture unit_parity.js asserts, and checks that every key
// the tables name is in the vendored set.
func TestParityTreeIcons(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.TreeIcons) == 0 {
		t.Fatal("no tree icon cases in parity fixtures")
	}
	for _, c := range f.TreeIcons {
		key := siteIconName(c.Name, c.Kind)
		if key != c.Key || siteIconColor[key] != c.Color {
			t.Errorf("%s %q: key %q color %q, fixture %q %q", c.Kind, c.Name, key, siteIconColor[key], c.Key, c.Color)
		}
	}
	for _, m := range []map[string]string{siteIconFilenames, siteIconExt} {
		for name, key := range m {
			if _, ok := sitePagesIcons[key]; !ok {
				t.Errorf("%s: icon key %q is not in icons.js", name, key)
			}
		}
	}
	for _, key := range []string{"folder", "folder-open", "git", "symlink", "file"} {
		if _, ok := sitePagesIcons[key]; !ok {
			t.Errorf("icon key %q is not in icons.js", key)
		}
	}
}

// TestParityChipKinds asserts the page renders the first chip of each kind with the class, glyph and text unit_parity.js asserts on the app's chip.
func TestParityChipKinds(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.ChipKinds) == 0 {
		t.Fatal("no chip kind cases in parity fixtures")
	}
	chipRe := regexp.MustCompile(`^<(?:a|span) class="([^"]*)"[^>]*>(.*)</(?:a|span)>$`)
	for _, c := range f.ChipKinds {
		t.Run(c.Name, func(t *testing.T) {
			msg := &sitePageMsg{Ext: c.Ext, SHA: strings.Repeat("a", 40), Short: strings.Repeat("a", 12), Message: "Subject", Header: &protocol.Header{Ext: c.Ext, Fields: c.Header}}
			it := &sitePageItem{Msg: msg, Resolved: msg}
			chips := siteItemChips(it, nil, nil, "", 0)
			if c.Source == "feedback" {
				chips = buildSiteReply(it, nil, parityRefAsHref, nil).Chips
			}
			i := slices.IndexFunc(chips, func(chip sitePageChip) bool { return chip.Kind == c.Kind })
			if i < 0 {
				t.Fatalf("no %s chip in %v", c.Kind, chips)
			}
			if chips[i].Icon != c.Glyph {
				t.Errorf("glyph = %q, want %q", chips[i].Icon, c.Glyph)
			}
			var b strings.Builder
			if err := sitePageTemplates.ExecuteTemplate(&b, "chip", chips[i]); err != nil {
				t.Fatal(err)
			}
			m := chipRe.FindStringSubmatch(b.String())
			if m == nil || m[1] != c.Class || m[2] != c.Label {
				t.Errorf("chip = %s, want class %q and text %q", b.String(), c.Class, c.Label)
			}
		})
	}
}

// TestParityCountChips asserts a static entry carries the count chips unit_parity.js asserts on the app's card, the verdicts read from the replies of a pull request.
func TestParityCountChips(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.CountChips) == 0 {
		t.Fatal("no count chip cases in parity fixtures")
	}
	for _, c := range f.CountChips {
		t.Run(c.Name, func(t *testing.T) {
			it := pagesTestRoot(c.Ext, "a", "Subject", c.Header)
			verdicts := slices.Repeat([]string{"approved"}, c.Counts.Approved)
			verdicts = append(verdicts, slices.Repeat([]string{"changes-requested"}, c.Counts.ChangesRequested)...)
			// Each comment that is not a verdict counts through resolve.InteractionCounts, and a feedback reply as a reply.
			feedback := min(c.Counts.Comments, len(verdicts))
			it.Counts = resolve.Counts{Comments: c.Counts.Comments - feedback, Reposts: c.Counts.Reposts, Quotes: c.Counts.Quotes}
			for i := range feedback {
				reply := pagesTestRoot("review", "b", "A note", map[string]string{"type": "feedback", "review-state": verdicts[i]})
				reply.Msg.Email = fmt.Sprintf("reviewer%d@example.com", i)
				it.Replies = append(it.Replies, reply)
			}
			entry := buildSiteListEntry(it, nil, nil, siteEntryCounts{Sub: c.Sub, Issues: c.Issues}, nil)
			got := make([]string, 0, len(entry.Chips))
			for _, chip := range entry.Chips {
				got = append(got, chipLabelText(chip))
			}
			if !slices.Equal(got, c.ExpectChips) {
				t.Errorf("chips = %q, want %q", got, c.ExpectChips)
			}
		})
	}
}

// TestParityMarkdownLinks asserts siteMDHref gives a link the href that the markdown render of the app gives, against the fixture unit_parity.js also asserts.
func TestParityMarkdownLinks(t *testing.T) {
	l := loadParityFixtures(t).MarkdownLinks
	if len(l.Cases) == 0 {
		t.Fatal("no markdown link cases in parity fixtures")
	}
	docs := make([]siteFileDoc, 0, len(l.Pages))
	for path, key := range l.Pages {
		docs = append(docs, siteFileDoc{Path: path, Key: key})
	}
	site := sitePageSite{URL: l.Base}
	ctx := siteMarkdownContext{AppBase: sitePageAppURL(site, ""), Branch: l.Branch, Doc: l.Doc, Pages: siteFilePageHrefs(site, docs)}
	for _, c := range l.Cases {
		t.Run(c.Name, func(t *testing.T) {
			want := c.Expect
			if strings.HasPrefix(want, "#") {
				want = l.Base + "index.html" + want
			}
			if got := siteMDHref(c.Raw, ctx); got != want {
				t.Errorf("siteMDHref(%q) = %q, want %q", c.Raw, got, want)
			}
		})
	}
}

// TestParityMarkdownImages asserts the page gives each image of a markdown body the src and the referrerpolicy that the app gives, against the fixture unit_parity.js also asserts.
func TestParityMarkdownImages(t *testing.T) {
	cases := loadParityFixtures(t).MarkdownImages
	if len(cases) == 0 {
		t.Fatal("no markdown image cases in parity fixtures")
	}
	img := regexp.MustCompile(`<img\b[^>]*>`)
	attr := func(tag, name string) string {
		if m := regexp.MustCompile(`\s` + name + `="([^"]*)"`).FindStringSubmatch(tag); m != nil {
			return html.UnescapeString(m[1])
		}
		return ""
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			got := []string{}
			for _, tag := range img.FindAllString(renderSiteMarkdown(c.Source, siteMarkdownContext{}), -1) {
				if src, policy := attr(tag, "src"), attr(tag, "referrerpolicy"); src != "" || policy != "" {
					got = append(got, src+"|"+policy)
				}
			}
			if !slices.Equal(got, c.Expect) {
				t.Errorf("got %q, want %q", got, c.Expect)
			}
		})
	}
}

// TestParityQuoteBox asserts the page writes the variant, the head bits and the classes of the head and the body of each quote box case it builds, against the fixture unit_parity.js also asserts.
func TestParityQuoteBox(t *testing.T) {
	f := loadParityFixtures(t)
	if len(f.QuoteBoxes) != 3 {
		t.Fatalf("parity fixtures hold %d quote box cases, want 3", len(f.QuoteBoxes))
	}
	for _, c := range f.QuoteBoxes {
		if !strings.Contains(sitePageTemplateText, `{{with .Quote}}<div class="{{.Variant}}"><div class="`+c.HeadClass+`">`) || !strings.Contains(sitePageTemplateText, `<div class="`+c.BodyClass+` body-clamp">`) {
			t.Errorf("%s: the page template does not write the head class %q and the body class %q", c.Name, c.HeadClass, c.BodyClass)
		}
		if !c.Page {
			continue
		}
		msg := protocol.ParseMessage(c.Message)
		if msg == nil {
			t.Fatalf("%s: the message has no header", c.Name)
		}
		q := buildSiteQuote(pagesTestRoot("social", "a", c.Message, msg.Header.Fields), parityRefAsHref, nil, nil)
		if q == nil {
			t.Errorf("%s: the page builds no quote box", c.Name)
			continue
		}
		var head []string
		if q.Avatar != nil {
			head = append(head, "avatar")
		}
		if q.Glyph != "" {
			head = append(head, "type-glyph")
		}
		head = append(head, parityBitClasses(q.Meta, len(q.Meta))...)
		if q.Variant != c.Variant || strings.Join(head, ",") != strings.Join(c.Head, ",") {
			t.Errorf("%s: the page quote box is %q with the head %q, want %q with %q", c.Name, q.Variant, head, c.Variant, c.Head)
		}
	}
}
