// history_json_test.go - The JSON keys of a version of a history
package gitmsg

import (
	"encoding/json"
	"testing"
)

// TestMessageVersionJSON_hashKey: the JSON of a version of a history has the hash of its commit under the key Hash and its author under the key Author, and no key CommitHash, AuthorName or AuthorEmail.
func TestMessageVersionJSON_hashKey(t *testing.T) {
	data, err := json.Marshal(MessageVersion{})
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	if _, old := keys["CommitHash"]; old || keys["Hash"] != "" {
		t.Errorf("JSON of a version = %s, want the key Hash and no key CommitHash", data)
	}
	author, _ := keys["Author"].(map[string]any)
	_, name := keys["AuthorName"]
	_, email := keys["AuthorEmail"]
	if name || email || author["Name"] != "" || author["Email"] != "" {
		t.Errorf("JSON of a version = %s, want the key Author with Name and Email, and no key AuthorName or AuthorEmail", data)
	}
}
