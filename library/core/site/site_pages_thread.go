// site_pages_thread.go - thread assembly for the static pages: root and reply classification, version resolution through resolve.Items, and reply ordering
//
// Which types are roots follows the specs: specs/GITSOCIAL.md §1.1 and §1.3,
// specs/GITPM.md, specs/GITREVIEW.md and specs/GITRELEASE.md.

package site

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// sitePageMsg is one corpus entry with its GitMsg header parsed; Message is empty when the bodies corpus lags the index.
type sitePageMsg struct {
	Ext     string // items index (data branch) the entry came from
	SHA     string // full 40-hex sha
	Short   string // 12-hex identity refs and page keys use
	Idx     int    // position in the extension's ingestion-ordered corpus (branch order)
	Author  string
	Email   string
	TS      int64
	Subject string
	Text    string           // a comment, feedback, repost or quote's first line, from its index entry (siteMetaEntry)
	Excerpt string           // every other entry's excerpt, from its index entry (siteMetaEntry)
	Message string           // full raw commit message from the bodies corpus
	Header  *protocol.Header // nil for plain commits (implicit posts)
	// AdoptedAuthor, AdoptedEmail and AdoptedTime name an adopted copy's original author and time (siteMetaEntry)
	AdoptedAuthor string
	AdoptedEmail  string
	AdoptedTime   string
}

// sitePageItem is one resolved item: the canonical message plus the latest same-repo version's content and state.
type sitePageItem struct {
	Msg       *sitePageMsg // canonical (identity, author, creation time)
	Resolved  *sitePageMsg // latest version (== Msg when never edited)
	Edited    bool
	Retracted bool
	Depth     int             // visual indent of a nested reply, capped at resolve.ThreadMaxDepth
	parent    *sitePageItem   // the reply this one answers, nil when it answers the root
	host      *sitePageItem   // for a feedback: the root whose page shows it
	Replies   []*sitePageItem // for roots: the thread, parent before children, siblings by time
	Counts    resolve.Counts  // the live comments, reposts and quotes of the item, from resolve.InteractionCounts
	PM        sitePagePM      // the hierarchy, the members and the links of a pm item
}

// sitePagePM is the place of a pm item from resolve.Hierarchy, resolve.Members and resolve.Links.
type sitePagePM struct {
	Hierarchy resolve.HierarchyNode
	Members   resolve.Membership
	Links     resolve.LinkSet
}

// pageHeaderField returns a header field, "" when the header is absent.
func pageHeaderField(m *sitePageMsg, key string) string {
	if m == nil || m.Header == nil {
		return ""
	}
	return m.Header.Fields[key]
}

// pageMsgType returns a message's item type: the header type, else the extension's default.
func pageMsgType(m *sitePageMsg) string {
	if t := pageHeaderField(m, "type"); t != "" {
		return t
	}
	return resolve.DefaultType(m.Ext)
}

// pageReplyRootRef returns the reference naming the thread root a message replies to, or "" for a top-level item.
func pageReplyRootRef(m *sitePageMsg) string {
	if m.Header == nil {
		return ""
	}
	switch {
	case m.Header.Ext == "social" && m.Header.Fields["type"] == "comment":
		if ref := m.Header.Fields["original"]; ref != "" {
			return ref
		}
		return m.Header.Fields["reply-to"]
	case m.Header.Ext == "review" && m.Header.Fields["type"] == "feedback":
		if ref := m.Header.Fields["pull-request"]; ref != "" {
			return ref
		}
		return m.Header.Fields["original"]
	}
	return ""
}

// pageRefHashRe extracts the hex hash from a relation ref of any type, since a relation field can carry a non-commit ref type.
var pageRefHashRe = regexp.MustCompile(`[#:]([0-9a-f]{7,40})(?:@|$)`)

// pageLocalCommitHash resolves a reference to a same-repo 12-hex commit hash, or "" when it names another repository.
func pageLocalCommitHash(ref string) string {
	if !strings.HasPrefix(ref, "#") {
		return ""
	}
	m := pageRefHashRe.FindStringSubmatch(ref)
	if m == nil {
		return ""
	}
	hash := m[1]
	if len(hash) > 12 {
		hash = hash[:12]
	}
	return hash
}

// pageEntry returns the resolve entry of a page message: its sha, git author, author time, extension, header fields and adopted original.
func pageEntry(m *sitePageMsg) resolve.Entry {
	e := resolve.Entry{Hash: m.SHA, Author: m.Author, Email: m.Email, Time: m.TS, AdoptedAuthor: m.AdoptedAuthor, AdoptedEmail: m.AdoptedEmail, AdoptedTime: m.AdoptedTime}
	if m.Header != nil {
		e.Ext, e.Fields = m.Header.Ext, m.Header.Fields
	}
	return e
}

// pageEffectiveTime returns a message's display time through resolve.DisplayTime.
func pageEffectiveTime(m *sitePageMsg) int64 {
	return resolve.DisplayTime(pageEntry(m))
}

// pageDisplayAuthor returns a message's display author through resolve.DisplayAuthor.
func pageDisplayAuthor(m *sitePageMsg) (name, email string) {
	a := resolve.DisplayAuthor(pageEntry(m))
	return a.Name, a.Email
}

// pageItemType returns an item's type from the canonical header, which an edit cannot change, else the extension default.
func pageItemType(it *sitePageItem) string {
	return pageMsgType(it.Msg)
}

// pageItemField returns an item's resolved header field (GITMSG 1.5): a fixed field from the canonical, any other from the latest version alone; a retracted item keeps the canonical's under the retraction's.
func pageItemField(it *sitePageItem, key string) string {
	if slices.Contains(resolve.FixedFields, key) {
		return pageHeaderField(it.Msg, key)
	}
	if v := pageHeaderField(it.Resolved, key); v != "" || !it.Retracted {
		return v
	}
	return pageHeaderField(it.Msg, key)
}

// pageItemBody returns an item's resolved clean content, falling back to the indexed subject when no body was fetched.
func pageItemBody(it *sitePageItem) string {
	if it.Resolved.Message != "" {
		// Drop link reference definitions here, the one accessor every page builder reads an item through.
		return siteCleanContent(it.Resolved.Message)
	}
	return it.Resolved.Subject
}

// pageRowText returns a body-only row's text: the indexed first line, else the indexed subject of a shard from before the field.
func pageRowText(it *sitePageItem) string {
	if it.Resolved.Text != "" {
		return it.Resolved.Text
	}
	return it.Resolved.Subject
}

// pageRowExcerpt returns a titled row's excerpt: from the fetched body, else the indexed excerpt, so both page passes give one entry; a retracted row has none.
func pageRowExcerpt(it *sitePageItem) string {
	if it.Retracted {
		return ""
	}
	if it.Resolved.Message != "" {
		return siteExcerpt(pageItemBody(it))
	}
	return it.Resolved.Excerpt
}

// buildSitePageThreads resolves versions and assembles reply threads, returning each extension's top-level items newest-first: a comment is in the thread of resolve.Threads, a feedback under the item it names with the thread of the feedback under it, and a reply with no local root is dropped.
func buildSitePageThreads(msgs map[string][]sitePageMsg) map[string][]*sitePageItem {
	var all []*sitePageMsg
	for ext := range msgs {
		for i := range msgs[ext] {
			all = append(all, &msgs[ext][i])
		}
	}
	entries := make([]resolve.Entry, len(all))
	for i, m := range all {
		entries[i] = pageEntry(m)
	}
	// The page builder does not know the identity of its repository, so only a relative edits reference counts.
	resolved := resolve.Items(entries, "")
	members, counts := resolve.Threads(entries, resolved, ""), resolve.InteractionCounts(entries, resolved, "")
	hierarchy, pmMembers, links := resolve.Hierarchy(entries, resolved, ""), resolve.Members(entries, resolved, ""), resolve.Links(entries, resolved, "")
	items := make([]*sitePageItem, 0, len(resolved))
	byShort := make(map[string]*sitePageItem, len(resolved))
	for i, r := range resolved {
		it := &sitePageItem{Msg: all[r.Versions[0]], Resolved: all[r.Versions[len(r.Versions)-1]], Edited: r.Edited, Retracted: r.Retracted, Counts: counts[i], PM: sitePagePM{Hierarchy: hierarchy[i], Members: pmMembers[i]}}
		// A retracted item shows no links that other items give it.
		if !r.Retracted {
			it.PM.Links = links[i]
		}
		items = append(items, it)
		byShort[it.Msg.Short] = it
	}
	roots := map[string][]*sitePageItem{}
	var hosted []*sitePageItem
	for i, it := range items {
		ref := pageReplyRootRef(it.Msg)
		if ref == "" {
			roots[it.Msg.Ext] = append(roots[it.Msg.Ext], it)
			continue
		}
		if m := members[i]; m.Root >= 0 {
			if m.Parent >= 0 {
				it.parent = items[m.Parent]
			}
			items[m.Root].Replies = append(items[m.Root].Replies, it)
			continue
		}
		if pageItemType(it) == "comment" {
			continue
		}
		if root := pageResolveRoot(byShort, ref); root != nil && root != it {
			if parentHash := pageLocalCommitHash(pageHeaderField(it.Msg, "reply-to")); parentHash != "" {
				if parent := byShort[parentHash]; parent != nil && parent != root {
					it.parent = parent
				}
			}
			root.Replies = append(root.Replies, it)
			it.host, hosted = root, append(hosted, it)
		}
	}
	// The page of a feedback is the page of its host, so the thread of the feedback is on that page one level under it.
	for _, fb := range hosted {
		for _, r := range fb.Replies {
			if r.parent == nil {
				r.parent = fb
			}
		}
		fb.host.Replies, fb.Replies = append(fb.host.Replies, fb.Replies...), nil
	}
	for ext := range roots {
		for _, r := range roots[ext] {
			r.Replies = pageOrderReplies(r.Replies)
		}
		rs := roots[ext]
		sort.Slice(rs, func(i, j int) bool {
			ti, tj := pageEffectiveTime(rs[i].Msg), pageEffectiveTime(rs[j].Msg)
			if ti != tj {
				return ti > tj
			}
			return rs[i].Msg.SHA > rs[j].Msg.SHA
		})
	}
	return roots
}

// pageOrderReplies orders a root's replies through resolve.OrderThread and sets the depth of each.
func pageOrderReplies(replies []*sitePageItem) []*sitePageItem {
	index := make(map[*sitePageItem]int, len(replies))
	for i, r := range replies {
		index[r] = i
	}
	nodes := make([]resolve.ThreadNode, len(replies))
	for i, r := range replies {
		parent, ok := index[r.parent]
		if !ok {
			parent = -1
		}
		nodes[i] = resolve.ThreadNode{Hash: r.Msg.SHA, Time: pageEffectiveTime(r.Msg), Parent: parent}
	}
	out := make([]*sitePageItem, 0, len(replies))
	for _, p := range resolve.OrderThread(nodes) {
		r := replies[p.Node]
		r.Depth = p.Depth
		out = append(out, r)
	}
	return out
}

// pageResolveRoot follows the reference of a feedback to its top-level item, walking up a bounded chain when the item it names is itself a reply.
func pageResolveRoot(byShort map[string]*sitePageItem, ref string) *sitePageItem {
	target := byShort[pageLocalCommitHash(ref)]
	for depth := 0; target != nil && depth < 16; depth++ {
		up := pageReplyRootRef(target.Msg)
		if up == "" {
			return target
		}
		next := byShort[pageLocalCommitHash(up)]
		if next == nil || next == target {
			return target
		}
		target = next
	}
	return target
}

// readSitePagesMeta reads back one extension's metadata index into parsed page messages, oldest-first, with no bodies attached.
func readSitePagesMeta(client *objstore.Client, prefix, ext string, items *siteShardManifest) ([]sitePageMsg, error) {
	meta, err := readAllShardEntries(client, prefix, ext, itemsCorpus, items)
	if err != nil {
		return nil, err
	}
	msgs := make([]sitePageMsg, 0, len(meta))
	for _, e := range meta {
		if len(e.SHA) != 40 {
			continue
		}
		msgs = append(msgs, sitePageMsg{
			Ext: ext, SHA: e.SHA, Short: e.SHA[:12], Idx: len(msgs), Author: e.Author, Email: e.Email,
			TS: e.TS, Subject: e.Subject, Text: e.Text, Excerpt: e.Excerpt, Header: protocol.ParseHeader(e.Header),
			AdoptedAuthor: e.AdoptedAuthor, AdoptedEmail: e.AdoptedEmail, AdoptedTime: e.AdoptedTime,
		})
	}
	return msgs, nil
}

// readSitePagesCorpus reads back one extension's metadata index and bodies corpus together, the full-regen path.
func readSitePagesCorpus(client *objstore.Client, prefix, ext string, items *siteShardManifest) ([]sitePageMsg, error) {
	msgs, err := readSitePagesMeta(client, prefix, ext, items)
	if err != nil {
		return nil, err
	}
	bodiesManifest, err := readBodiesManifest(client, prefix, ext)
	if err != nil {
		return nil, err
	}
	if bodiesManifest == nil {
		return msgs, nil
	}
	entries, err := readAllShardEntries(client, prefix, ext, bodiesCorpus, bodiesManifest)
	if err != nil {
		return nil, err
	}
	bodies := make(map[string]string, len(entries))
	for _, e := range entries {
		bodies[e.SHA] = e.Message
	}
	for i := range msgs {
		msgs[i].Message = bodies[msgs[i].SHA]
	}
	return msgs, nil
}

// attachThreadBodies reads back the bodies the affected threads render, the canonical of a root included for its quote box.
func attachThreadBodies(client *objstore.Client, prefix string, affected []*sitePageItem) error {
	var msgs []*sitePageMsg
	for _, r := range affected {
		msgs = append(msgs, r.Msg, r.Resolved)
		for _, rep := range r.Replies {
			msgs = append(msgs, rep.Resolved)
		}
	}
	return attachMsgBodies(client, prefix, msgs)
}

// attachRootBodies reads back the given roots' own bodies alone, which is all a feed entry renders.
func attachRootBodies(client *objstore.Client, prefix string, items []*sitePageItem) error {
	msgs := make([]*sitePageMsg, 0, len(items))
	for _, it := range items {
		msgs = append(msgs, it.Resolved)
	}
	return attachMsgBodies(client, prefix, msgs)
}

// attachMsgBodies fetches the still-missing bodies, grouped per extension so each corpus is scanned once.
func attachMsgBodies(client *objstore.Client, prefix string, msgs []*sitePageMsg) error {
	need := map[string][]*sitePageMsg{}
	for _, m := range msgs {
		if m.Message == "" {
			need[m.Ext] = append(need[m.Ext], m)
		}
	}
	for ext, group := range need {
		shas := make(map[string]bool, len(group))
		for _, m := range group {
			shas[m.SHA] = true
		}
		bodies, err := readBodiesBySHAs(client, prefix, ext, shas)
		if err != nil {
			return err
		}
		for _, m := range group {
			m.Message = bodies[m.SHA]
		}
	}
	return nil
}

// readBodiesBySHAs fetches the given shas' bodies from one corpus, head first then sealed shards newest to oldest, stopping once all are found. need is consumed.
func readBodiesBySHAs(client *objstore.Client, prefix, ext string, need map[string]bool) (map[string]string, error) {
	out := make(map[string]string, len(need))
	manifest, err := readBodiesManifest(client, prefix, ext)
	if err != nil || manifest == nil {
		return out, err
	}
	take := func(entries []siteBodyEntry) {
		for _, e := range entries {
			if need[e.SHA] {
				out[e.SHA] = e.Message
				delete(need, e.SHA)
			}
		}
	}
	head, err := readBodyDocItems(client, prefix+bodiesCorpus.headKey(ext))
	if err != nil {
		return nil, err
	}
	take(head)
	for i := len(manifest.Shards) - 1; i >= 0 && len(need) > 0; i-- {
		entries, err := readBodyDocItems(client, prefix+bodiesCorpus.dir(ext)+manifest.Shards[i].Key)
		if err != nil {
			return nil, err
		}
		take(entries)
	}
	return out, nil
}

// readAllShardEntries reads one corpus's full entry list: every sealed shard in manifest order, then the head.
func readAllShardEntries[E shardEntry](client *objstore.Client, prefix, ext string, corpus shardCorpus[E], manifest *siteShardManifest) ([]E, error) {
	var out []E
	for _, s := range manifest.Shards {
		entries, err := readDocItems[E](client, prefix+corpus.dir(ext)+s.Key)
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}
	head, err := readDocItems[E](client, prefix+corpus.headKey(ext))
	if err != nil {
		return nil, err
	}
	return append(out, head...), nil
}
