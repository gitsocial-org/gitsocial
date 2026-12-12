// display_test.go - The actor of each kind of row of the corpus against the rule of the actor
package resolve

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// TestActor_rule: an adoption is an act of its git author at its git time; another row acts as the author and the time that it shows.
func TestActor_rule(t *testing.T) {
	want := map[string]struct {
		author Author
		time   int64
	}{
		"the git author of a plain item":                                   {Author{"Ada", "ada@example.com"}, 1750000000},
		"the origin author and time of an imported item":                   {Author{"Alice", "alice@example.com"}, 1717200000},
		"the adopter of an adopted copy of a plain item":                   {Author{"Maintainer", "maint@example.com"}, 1750000000},
		"the adopter of an adopted copy of an imported item":               {Author{"Maintainer", "maint@example.com"}, 1750000000},
		"the closer of a close that adopts an imported item in one commit": {Author{"Maintainer", "maint@example.com"}, 1750000000},
		"an adopts field that names no section is an adoption":             {Author{"Maintainer", "maint@example.com"}, 1750000000},
		"the git author of an edit of a plain item":                        {Author{"Bob", "bob@example.com"}, 1750000100},
		"the git author of an edit of an adopted copy":                     {Author{"Maintainer", "maint@example.com"}, 1750000100},
		"the origin author and time of an imported edit":                   {Author{"Dan", "dan@example.com"}, 1719792000},
	}
	cases := readCorpus(t, filepath.Join(corpusDir, "actor.json"))
	if len(cases) != len(want) {
		t.Fatalf("actor.json has %d cases, want %d", len(cases), len(want))
	}
	for _, c := range cases {
		var in struct {
			Commit corpusMessage `json:"commit"`
		}
		if err := json.Unmarshal(c.In, &in); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		w, ok := want[c.Name]
		if !ok {
			t.Fatalf("%s: no expected actor", c.Name)
		}
		if a, unix := Actor(messageEntry(in.Commit)); a != w.author || unix != w.time {
			t.Errorf("%s: Actor() = %q <%s> %d, want %q <%s> %d", c.Name, a.Name, a.Email, unix, w.author.Name, w.author.Email, w.time)
		}
	}
}
