// social_test.go - The merge that hides a close: by the actor of the two edits, and by the index of the merges as by the definition
package resolve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestMergeHidesClose_comparesTheActor: a close that shows another author than its actor is hidden by a merge of its actor, and a close by another actor is not.
func TestMergeHidesClose_comparesTheActor(t *testing.T) {
	const adopts = "https://example.com/bob/fork#commit:b0b000000001@gitmsg/pm"
	item := protocol.CommitKey{Hash: "cc0000000011"}
	merged := Entry{Author: "Ada", Email: "ada@example.com", Time: 1750000100, Fields: map[string]string{"closes": "#commit:cc0000000011@gitmsg/pm"}}
	closedBy := func(email string) Entry {
		return Entry{Author: "Ada", Email: email, Time: 1750000101, Fields: map[string]string{"edits": "#commit:cc0000000011@gitmsg/pm", "state": "closed", "adopts": adopts},
			AdoptedAuthor: "Bob", AdoptedEmail: "bob@example.com", AdoptedTime: "2025-01-20T10:00:00Z"}
	}
	if !mergeHidesClose(closedBy("ada@example.com"), merged, item) {
		t.Errorf("a close by the actor of the merge that shows Bob is not hidden")
	}
	if mergeHidesClose(closedBy("bob@example.com"), merged, item) {
		t.Errorf("a close by another actor is hidden")
	}
}

// timelineCorpusSets is the number of generated sets that timeline.json holds.
const timelineCorpusSets = 6

// generatedTimelineSet returns a set of issues, pull requests, merges and closes: persons with an equal, a different and an empty email, closes -1 to 61 seconds after a merge, equal times, and edits in four forms (plain, origin-time, adopted, a time that does not parse).
func generatedTimelineSet(r *rand.Rand) corpusSet {
	persons := [][2]string{{"Ada", "ada@example.com"}, {"Ada", " ADA@example.com"}, {"Bob", "bob@example.com"}, {"Eve", ""}}
	base := []int64{0, 1750000000}[r.Intn(2)]
	var commits []corpusMessage
	sha := func(kind, n int) string { return fmt.Sprintf("%02x%010x", kind, n) + strings.Repeat("0", 28) }
	ref := func(s, ext string) string { return "#commit:" + s[:12] + "@gitmsg/" + ext }
	rfc := func(unix int64) string { return time.Unix(unix, 0).UTC().Format(time.RFC3339) }
	add := func(s string, person [2]string, at int64, subject, header string) {
		commits = append(commits, corpusMessage{SHA: s, Author: person[0], Email: person[1], Time: at, Message: subject + "\n\nGitMsg: " + header})
	}
	// edit adds an edit whose actor is the person at the time, in one of four forms.
	edit := func(s string, person [2]string, at int64, subject, header string) {
		gitAt, extra, section := at, "", ""
		switch r.Intn(4) {
		case 1:
			gitAt, extra = base+int64(r.Intn(400)), fmt.Sprintf(`; origin-time="%s"`, rfc(at))
		case 2:
			adopts := "https://example.com/carol/fork#commit:" + sha(0xc0, r.Intn(1<<20))[:12] + "@gitmsg/pm"
			extra = fmt.Sprintf(`; adopts="%s"`, adopts)
			section = fmt.Sprintf("\nGitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Carol\"; email=\"carol@example.com\"; time=\"%s\"; ref=\"%s\"; v=\"0.1.0\"\n > %s", rfc(base+int64(r.Intn(400))), adopts, subject)
		case 3:
			extra = `; origin-time="not a time"`
		}
		add(s, person, gitAt, subject, header+extra+`; v="0.1.0"`+section)
	}
	issues := make([]string, 2+r.Intn(3))
	for i := range issues {
		issues[i] = sha(0x11, i)
		add(issues[i], persons[r.Intn(len(persons))], base, "An issue", `ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	}
	mergers, mergedAt := make([][2]string, 0, 6), make([]int64, 0, 6)
	edits := 0
	for p := range 1 + r.Intn(3) {
		pr := sha(0x22, p)
		var closes []string
		for _, issue := range issues {
			if r.Intn(2) == 0 {
				closes = append(closes, ref(issue, "pm"))
			}
		}
		if len(closes) == 0 {
			closes = []string{ref(sha(0xff, p), "pm")}
		}
		fields := fmt.Sprintf(`ext="review"; type="pull-request"; closes="%s"`, strings.Join(closes, ","))
		add(pr, persons[r.Intn(len(persons))], base, "A change", fields+`; state="open"; v="0.1.0"`)
		for range 1 + r.Intn(2) {
			person, at := persons[r.Intn(len(persons))], base+int64(r.Intn(300))
			if len(mergedAt) > 0 && r.Intn(3) == 0 {
				at = mergedAt[r.Intn(len(mergedAt))]
			}
			mergers, mergedAt = append(mergers, person), append(mergedAt, at)
			edits++
			edit(sha(0x33, edits), person, at, "A change", fields+fmt.Sprintf(`; edits="%s"; state="merged"`, ref(pr, "review")))
			edits++
			edit(sha(0x33, edits), person, at+1, "A change", fields+fmt.Sprintf(`; edits="%s"; state="open"`, ref(pr, "review")))
		}
	}
	gaps := []int64{-1, 0, 1, 59, 60, 61}
	r.Shuffle(len(gaps), func(i, j int) { gaps[i], gaps[j] = gaps[j], gaps[i] })
	for n := range len(gaps) + r.Intn(4) {
		m := r.Intn(len(mergedAt))
		person := mergers[m]
		if r.Intn(2) == 0 {
			person = persons[r.Intn(len(persons))]
		}
		at := mergedAt[m] + gaps[n%len(gaps)]
		issue := issues[r.Intn(len(issues))]
		edits++
		edit(sha(0x44, edits), person, at, "An issue", fmt.Sprintf(`ext="pm"; type="issue"; edits="%s"; state="closed"`, ref(issue, "pm")))
		edits++
		edit(sha(0x44, edits), person, at+2, "An issue", fmt.Sprintf(`ext="pm"; type="issue"; edits="%s"; state="open"`, ref(issue, "pm")))
	}
	r.Shuffle(len(commits), func(i, j int) { commits[i], commits[j] = commits[j], commits[i] })
	return corpusSet{Commits: commits}
}

// timelineByDefinition is Timeline with each merge of the set tried for each close.
func timelineByDefinition(entries []Entry, items []Item, repoURL protocol.RepoID) []TimelineEntry {
	var merges []Entry
	for _, it := range items {
		for k, v := range it.Versions {
			if it.Actions[k] == "merged" {
				merges = append(merges, entries[v])
			}
		}
	}
	var out []TimelineEntry
	for i, it := range items {
		if it.Retracted {
			continue
		}
		key := protocol.CommitKey{RepoURL: repoURL, Hash: entryKey(entries[it.Versions[0]])}
		for k, v := range it.Versions {
			action := it.Actions[k]
			if k > 0 && action == "" {
				continue
			}
			if action == "closed" && slices.ContainsFunc(merges, func(m Entry) bool { return mergeHidesClose(entries[v], m, key) }) {
				continue
			}
			out = append(out, TimelineEntry{Item: i, Version: k, Action: action})
		}
	}
	return out
}

// TestTimeline_equalsTheDefinition: on generated sets, Timeline hides the closes that mergeHidesClose with one merge of the set hides, and timeline.json holds the first sets.
func TestTimeline_equalsTheDefinition(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var generated []corpusCase
	hidden, shown := 0, 0
	for n := range 300 {
		raw, err := json.Marshal(generatedTimelineSet(r))
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		in, entries, items, _, err := corpusItems(raw)
		if err != nil {
			t.Fatalf("read set %d: %v", n+1, err)
		}
		got, want := Timeline(entries, items, protocol.RepoID(in.Repo)), timelineByDefinition(entries, items, protocol.RepoID(in.Repo))
		if !slices.Equal(got, want) {
			t.Errorf("set %d: Timeline = %v, the definition gives %v; input %s", n+1, got, want, raw)
		}
		for _, it := range items {
			for _, action := range it.Actions {
				if action == "closed" {
					hidden++
				}
			}
		}
		for _, e := range want {
			if e.Action == "closed" {
				shown++
			}
		}
		if n < timelineCorpusSets {
			generated = append(generated, corpusCase{Name: fmt.Sprintf("generated set %d: merges and closes by equal, different and empty persons, -1 to 61 seconds apart, in four forms of an edit", n+1), Fn: "Timeline", In: raw})
		}
	}
	if hidden -= shown; hidden == 0 || shown == 0 {
		t.Fatalf("the sets hide %d closes and show %d, want both", hidden, shown)
	}
	path := filepath.Join(corpusDir, "timeline.json")
	var cases, stored []corpusCase
	for _, c := range readCorpus(t, path) {
		if strings.HasPrefix(c.Name, "generated set ") {
			stored = append(stored, c)
		} else {
			cases = append(cases, c)
		}
	}
	if *updateCorpus {
		for _, c := range generated {
			want, err := corpusTimeline(c.In)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			c.Want = canonicalJSON(t, want)
			cases = append(cases, c)
		}
		writeCorpus(t, path, cases)
		return
	}
	if len(stored) != len(generated) {
		t.Fatalf("timeline.json holds %d generated sets, want %d: run go test ./library/core/resolve -update", len(stored), len(generated))
	}
	for i, c := range generated {
		if stored[i].Name != c.Name || !bytes.Equal(canonicalJSON(t, stored[i].In), canonicalJSON(t, c.In)) {
			t.Errorf("timeline.json does not hold %s: run go test ./library/core/resolve -update", c.Name)
		}
	}
}

// TestTimeline_candidatesOfAClose: a close tries only the merges of the person of its actor in the 60 seconds before it.
func TestTimeline_candidatesOfAClose(t *testing.T) {
	const base = int64(1750000000)
	closed := Entry{Email: "ada@example.com", Time: base + 7000}
	inWindow := func(m Entry) bool {
		return PersonKey(m.Email) == PersonKey(closed.Email) && m.Time <= closed.Time && m.Time >= closed.Time-60
	}
	check := func(name string, merges []Entry) {
		t.Helper()
		times, groups := mergeIndex(merges)
		got := mergeCandidates(closed, times, groups)
		want := 0
		for _, m := range merges {
			if inWindow(m) {
				want++
			}
		}
		if len(got) != want || want == 0 {
			t.Errorf("%s: %d candidates, want the %d merges of the person in the window", name, len(got), want)
		}
		for _, m := range got {
			if !inWindow(merges[m]) {
				t.Errorf("%s: the candidate %+v is not in the window", name, merges[m])
			}
		}
	}
	one := make([]Entry, 2000)
	for i := range one {
		one[i] = Entry{Email: "ada@example.com", Time: base + int64(i)*7}
	}
	check("2 000 merges of one person", one)
	many := make([]Entry, 0, 2002)
	for i := range 2000 {
		many = append(many, Entry{Email: fmt.Sprintf("p%d@example.com", i%50), Time: base + 7000 - int64(i%40)*2})
	}
	many = append(many, Entry{Email: "ada@example.com", Time: base + 6990}, Entry{Email: "Ada@Example.com", Time: base + 6950})
	check("merges of 50 persons", many)
}
