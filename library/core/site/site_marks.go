// site_marks.go - the records of the signatures that a push checked: .gitsocial/site/verified.json
package site

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// Mark is the fact of one commit in the cache of the pusher: the email, the source and the forge host of a positive binding of its key to its git author email, Denied for a denial of the domain source, or ForgeKey for a key of a forge with no other fact.
type Mark struct {
	Email, Source, Host string
	Denied, ForgeKey    bool
}

// MarkSource returns the facts of the signed commits of a repository by the 12-character hash of the cache; a nil source has none.
type MarkSource func(protocol.RepoID) (map[string]Mark, error)

const (
	// siteMarksKey holds the records of the checked signatures of the commits that the bucket refs reach.
	siteMarksKey = ".gitsocial/site/verified.json"
	// siteMarksVersion is the schema of the file; an older version reads as absent, and a newer one is not written over.
	siteMarksVersion = 1
	// siteMarkRenewDays is the age in days after which an attested commit gets the check of the pusher again.
	siteMarkRenewDays = 30
	// siteMarkEndDays is the age in days after which a record is deleted.
	siteMarkEndDays = 90
)

// siteMarkCheck is one record: on the UTC day On, the cache of By held a good signature and a positive binding of its key to Email from Source, with the forge Host.
type siteMarkCheck struct {
	By     string `json:"by"`
	On     string `json:"on"`
	Source string `json:"source"`
	Host   string `json:"host"`
	Email  string `json:"email"`
}

// siteMarks is the verified.json document: the distinct checks, sorted, and the index of the check of each full commit hash.
type siteMarks struct {
	V       int             `json:"v"`
	Checks  []siteMarkCheck `json:"checks"`
	Commits map[string]int  `json:"commits"`
}

// syncSiteMarks merges the facts of the cache of the pusher into the records of the bucket; a failure is one note and leaves the file of the bucket as it is.
func syncSiteMarks(in passInputs) {
	if err := mergeSiteMarks(in); err != nil {
		in.note.Call("signature records: "+err.Error(), 0, 0)
	}
}

// mergeSiteMarks reads the facts, and with at least one it reads the file, the pushed commits and the shared prefixes, and writes the merged records.
func mergeSiteMarks(in passInputs) error {
	if in.marks == nil {
		return nil
	}
	facts, err := in.marks(in.ws.RepoURL)
	if err != nil {
		return fmt.Errorf("read the cache: %w", err)
	}
	if len(facts) == 0 {
		return nil
	}
	records, raw, err := readSiteMarks(in.client, in.prefix)
	if err != nil {
		return err
	}
	pushed, complete, err := pushedCommits(in.src, in.refs)
	if err != nil {
		return err
	}
	shared, err := sharedPrefixes(in.src, pushed, facts)
	if err != nil {
		return err
	}
	return writeSiteMarks(in.client, in.prefix, mergeMarkRecords(records, facts, pushed, shared, complete, in.ws.Email, in.ws.Today), raw)
}

// mergeMarkRecords applies the record rule: an attested pushed commit gets the check of the pusher when its record is absent, older than 30 days, after today or of another email, a record of no email of another source; a denial deletes a dns record; the ForgeKey fact deletes a record with an email; a record older than 90 days or more than one day after today ends; a record of a commit that no ref reaches ends only with a complete set.
func mergeMarkRecords(records map[string]siteMarkCheck, facts map[string]Mark, pushed []string, shared map[string]bool, complete bool, by, on string) map[string]siteMarkCheck {
	next := make(map[string]siteMarkCheck, len(records))
	for hash, check := range records {
		if age, ok := markAgeDays(check.On, on); ok && age <= siteMarkEndDays && age >= -1 {
			next[hash] = check
		}
	}
	reached := make(map[string]bool, len(pushed))
	for _, hash := range pushed {
		reached[hash] = true
		fact, ok := facts[hash[:12]]
		if !ok || shared[hash[:12]] {
			continue
		}
		current, has := next[hash]
		if fact.Denied {
			if has && current.Source == "dns" {
				delete(next, hash)
			}
			continue
		}
		if fact.ForgeKey {
			if has && current.Email != "" {
				delete(next, hash)
			}
			continue
		}
		samePerson := resolve.SamePerson(current.Email, fact.Email) || (current.Email == "" && fact.Email == "" && current.Source == fact.Source)
		if age, ok := markAgeDays(current.On, on); !has || !ok || age > siteMarkRenewDays || age < 0 || !samePerson {
			next[hash] = siteMarkCheck{By: by, On: on, Source: fact.Source, Host: fact.Host, Email: fact.Email}
		}
	}
	if complete {
		for hash := range next {
			if !reached[hash] {
				delete(next, hash)
			}
		}
	}
	return next
}

// markAgeDays returns the days from the UTC day from to the UTC day to, each as YYYY-MM-DD; ok is false for a day that does not parse.
func markAgeDays(from, to string) (int, bool) {
	start, okStart := resolve.ParseTime(from + "T00:00:00Z")
	end, okEnd := resolve.ParseTime(to + "T00:00:00Z")
	if !okStart || !okEnd {
		return 0, false
	}
	return int((end - start) / 86400), true
}

// pushedCommits returns the full hashes that the bucket tips in the local object database reach; complete is true when each tip is local and the clone is not shallow.
func pushedCommits(src *objstore.LocalCommitSource, refs map[string]string) ([]string, bool, error) {
	if src == nil {
		return nil, false, nil
	}
	tips, all := localTips(src, refs)
	if len(tips) == 0 {
		return nil, false, nil
	}
	out, err := siteGitCommand(src, append([]string{"rev-list"}, tips...)...).Output()
	if err != nil {
		return nil, false, fmt.Errorf("rev-list of the bucket tips: %w", gitError(err))
	}
	shallow, err := siteGitCommand(src, "rev-parse", "--is-shallow-repository").Output()
	if err != nil {
		return nil, false, fmt.Errorf("read the shallow state: %w", gitError(err))
	}
	return strings.Fields(string(out)), all && strings.TrimSpace(string(shallow)) == "false", nil
}

// sharedPrefixBatch bounds the prefixes of one git call, so the arguments stay short.
const sharedPrefixBatch = 1000

// sharedPrefixes returns the 12-character prefixes of the pushed commits with a fact that name more than one object of the local object database; git lists the objects of each prefix and reads no ref.
func sharedPrefixes(src *objstore.LocalCommitSource, pushed []string, facts map[string]Mark) (map[string]bool, error) {
	var prefixes []string
	for _, hash := range pushed {
		if _, ok := facts[hash[:12]]; ok && !slices.Contains(prefixes, hash[:12]) {
			prefixes = append(prefixes, hash[:12])
		}
	}
	shared := map[string]bool{}
	for start := 0; start < len(prefixes); start += sharedPrefixBatch {
		args := []string{"rev-parse"}
		for _, prefix := range prefixes[start:min(start+sharedPrefixBatch, len(prefixes))] {
			args = append(args, "--disambiguate="+prefix)
		}
		out, err := siteGitCommand(src, args...).Output()
		if err != nil {
			return nil, fmt.Errorf("list the objects of the prefixes of the pushed commits: %w", gitError(err))
		}
		objects := map[string]int{}
		for _, name := range strings.Fields(string(out)) {
			if len(name) >= 12 {
				objects[name[:12]]++
			}
		}
		for prefix, n := range objects {
			if n > 1 {
				shared[prefix] = true
			}
		}
	}
	return shared, nil
}

// readSiteMarks reads the records of the bucket by full hash and the decoded bytes of the file; an absent file, an older version or a version that is no number gives none, and a newer version or a file that does not parse is an error.
func readSiteMarks(client *objstore.Client, prefix string) (map[string]siteMarkCheck, []byte, error) {
	data, err := client.Get(prefix + siteMarksKey)
	if errors.Is(err, objstore.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", siteMarksKey, err)
	}
	raw, err := objstore.BrotliDecompress(data)
	if err != nil || !json.Valid(raw) {
		raw = data
	}
	var head struct {
		V any `json:"v"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", siteMarksKey, err)
	}
	if version, ok := head.V.(float64); ok && version > siteMarksVersion {
		return nil, nil, fmt.Errorf("%s has the version %v, newer than %d: the file stays as it is", siteMarksKey, version, siteMarksVersion)
	}
	if head.V != float64(siteMarksVersion) {
		return nil, nil, nil
	}
	var doc siteMarks
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse %s: %w", siteMarksKey, err)
	}
	records := make(map[string]siteMarkCheck, len(doc.Commits))
	for hash, index := range doc.Commits {
		if index >= 0 && index < len(doc.Checks) && len(hash) == 40 && strings.Trim(hash, "0123456789abcdef") == "" {
			records[hash] = doc.Checks[index]
		}
	}
	return records, raw, nil
}

// readSiteMarksDigest returns the first 12 hex characters of the sha256 of the decoded file, "" for no file, another version or a file that does not parse.
func readSiteMarksDigest(client *objstore.Client, prefix string) string {
	_, raw, err := readSiteMarks(client, prefix)
	if err != nil || raw == nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:12]
}

// writeSiteMarks writes the records when their bytes differ from the file, and deletes the key when no record is left.
func writeSiteMarks(client *objstore.Client, prefix string, records map[string]siteMarkCheck, raw []byte) error {
	if len(records) == 0 {
		if raw == nil {
			return nil
		}
		if err := client.Delete(prefix + siteMarksKey); err != nil {
			return fmt.Errorf("delete %s: %w", siteMarksKey, err)
		}
		return nil
	}
	data, err := json.Marshal(siteMarksDocument(records))
	if err != nil {
		return fmt.Errorf("marshal %s: %w", siteMarksKey, err)
	}
	if bytes.Equal(data, raw) {
		return nil
	}
	compressed, err := objstore.BrotliCompress(data, objstore.BrotliQualityFull)
	if err != nil {
		return fmt.Errorf("compress %s: %w", siteMarksKey, err)
	}
	return objstore.PutCompressed(client, prefix+siteMarksKey, compressed, "")
}

// siteMarksDocument builds the document of the records: each distinct check one time, sorted, so equal records give equal bytes.
func siteMarksDocument(records map[string]siteMarkCheck) siteMarks {
	var checks []siteMarkCheck
	for _, check := range records {
		if !slices.Contains(checks, check) {
			checks = append(checks, check)
		}
	}
	slices.SortFunc(checks, func(a, b siteMarkCheck) int {
		return cmp.Or(cmp.Compare(a.By, b.By), cmp.Compare(a.On, b.On), cmp.Compare(a.Source, b.Source), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Email, b.Email))
	})
	commits := make(map[string]int, len(records))
	for hash, check := range records {
		commits[hash] = slices.Index(checks, check)
	}
	return siteMarks{V: siteMarksVersion, Checks: checks, Commits: commits}
}
