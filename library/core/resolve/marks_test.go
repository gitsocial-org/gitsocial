// marks_test.go - The marks of each case of the corpus against results that a person wrote
package resolve

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// TestMarks_rules: each rule of the marks of an item, with its signed and its unsigned case, an import, an origin name, a copy and an edited copy, gives the author, editor and adopter marks of the table.
func TestMarks_rules(t *testing.T) {
	type marks struct{ author, editor, adopter bool }
	want := map[string]marks{
		"no edit, signed with a binding to the author":                             {true, false, false},
		"no edit, not signed":                                                      {false, false, false},
		"no edit, signed with a binding to another email":                          {false, false, false},
		"an edit of the same person, each signed":                                  {true, false, false},
		"an edit of the same person, the edit not signed":                          {false, false, false},
		"an edit of the same person, the first version not signed":                 {false, false, false},
		"an edit of another person, each signed":                                   {true, true, false},
		"an edit of another person, only the edit signed":                          {false, true, false},
		"an edit of another person, the edit not signed":                           {false, false, false},
		"an edit of another person, the edit signed with no binding to the editor": {false, false, false},
		"an import signed by the importer":                                         {false, false, false},
		"an origin name with no origin email":                                      {false, false, false},
		"an origin author of another email":                                        {false, false, false},
		"an origin author of the git email":                                        {true, false, false},
		"a copy signed by its adopter":                                             {false, false, true},
		"a copy not signed that names a signed commit of another person":           {false, false, false},
		"a copy edited by its adopter, each signed":                                {false, false, true},
		"a copy edited by its adopter, the edit not signed":                        {false, false, false},
		"a copy edited by another person, each signed":                             {false, true, true},
		"a copy edited by another person, the edit not signed":                     {false, false, false},
	}
	cases := readCorpus(t, filepath.Join(corpusDir, "marks.json"))
	if len(cases) != len(want) {
		t.Fatalf("marks.json has %d cases, want %d", len(cases), len(want))
	}
	for _, c := range cases {
		w, ok := want[c.Name]
		if !ok {
			t.Errorf("%s: no written result", c.Name)
			continue
		}
		first, shown, attested, err := marksInput(c.In)
		if err != nil {
			t.Fatalf("%s: read the input: %v", c.Name, err)
		}
		author, editor, adopter := Marks(first, shown, attested)
		if got := (marks{author, editor, adopter}); got != w {
			t.Errorf("%s: Marks() = %+v, want %+v", c.Name, got, w)
		}
	}
}

// marksInput returns the first version, the version that shows (the first version when the case has none) and the attested emails of a case of Marks.
func marksInput(raw json.RawMessage) (Entry, Entry, func(string) string, error) {
	var in struct {
		First    corpusMessage     `json:"first"`
		Shown    *corpusMessage    `json:"shown"`
		Attested map[string]string `json:"attested"`
	}
	err := json.Unmarshal(raw, &in)
	first := messageEntry(in.First)
	shown := first
	if in.Shown != nil {
		shown = messageEntry(*in.Shown)
	}
	return first, shown, func(hash string) string { return in.Attested[hash] }, err
}
