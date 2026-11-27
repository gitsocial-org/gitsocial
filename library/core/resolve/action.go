// action.go - The action a version shows on the timeline, derived from its header and the version before it
package resolve

import (
	"maps"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/text"
)

// Action returns the action of a version from its header fields and those of the version before it; a nil prev is a first version.
func Action(prev, cur map[string]string) string {
	if cur["retracted"] == "true" {
		return ""
	}
	if review := cur["review-state"]; review != "" && (prev == nil || review != prev["review-state"]) {
		return review
	}
	if prev == nil {
		return ""
	}
	state := cur["state"]
	switch {
	case state != "" && state != prev["state"]:
		return stateAction(state)
	case prev["draft"] == "true" && cur["draft"] != "true" && state == "open":
		return "ready"
	case gainsEmail(prev["assignees"], cur["assignees"]):
		return "assigned"
	case gainsEmail(prev["reviewers"], cur["reviewers"]):
		return "review-requested"
	}
	return ""
}

// Actions returns the action of each version from the header fields of each, the first version first.
func Actions(versions []map[string]string) []string {
	actions := make([]string, len(versions))
	var prev map[string]string
	for i, fields := range versions {
		actions[i] = Action(prev, fields)
		// A retraction is not the version before the next edit; the first version always is.
		if i > 0 && fields["retracted"] == "true" {
			continue
		}
		cur := maps.Clone(fields)
		if cur == nil {
			cur = map[string]string{}
		}
		// A version that omits a field keeps the value of the version before it.
		for _, field := range []string{"state", "review-state"} {
			if cur[field] == "" && prev[field] != "" {
				cur[field] = prev[field]
			}
		}
		prev = cur
	}
	return actions
}

// gainsEmail reports whether a comma-separated email list has an entry, compared with no case, that the list before it does not have.
func gainsEmail(prev, cur string) bool {
	before := text.SplitCSV(prev)
	for _, email := range text.SplitCSV(cur) {
		if !slices.ContainsFunc(before, func(p string) bool { return strings.EqualFold(p, email) }) {
			return true
		}
	}
	return false
}

// stateAction names the change to a state: an item that opens again is reopened, a sprint that goes active is started, and a return to planned is no action.
func stateAction(state string) string {
	switch state {
	case "open":
		return "reopened"
	case "active":
		return "started"
	case "planned":
		return ""
	}
	return state
}
