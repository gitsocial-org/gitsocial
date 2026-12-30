// actor_json_test.go - The JSON keys of the actor of a notification
package notifications

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNotificationJSON_actorKeys: the JSON of a notification has its actor under the key Actor with Name and Email.
func TestNotificationJSON_actorKeys(t *testing.T) {
	n := Notification{}
	n.Actor.Name, n.Actor.Email = "Ann", "ann@example.test"
	data, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"Actor":{"Name":"Ann","Email":"ann@example.test"}`; !strings.Contains(string(data), want) {
		t.Errorf("JSON of a notification = %s, want %s", data, want)
	}
}
