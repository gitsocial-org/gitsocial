// merge.go - The merge of three versions of an item that the accept of a proposal writes: the baseline that the proposer saw, the proposal and the current version
package proposals

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// ownerVersions returns the messages of the first version, of the latest same-repository version with an author time before the proposal (the first version when none is), and of the current version of an item.
func ownerVersions(canonical protocol.CommitKey, proposalTime time.Time) (first, baseline, current *protocol.Message, err error) {
	if first, err = cachedMessage(canonical); err != nil {
		return nil, nil, nil, fmt.Errorf("read the first version: %w", err)
	}
	history, err := cache.GetVersionHistory(canonical)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read the versions: %w", err)
	}
	baseline, current = first, first
	latest := true
	for _, v := range history {
		if v.Edit.RepoURL != canonical.RepoURL {
			continue
		}
		before := v.Timestamp.Unix() < proposalTime.Unix()
		if !latest && !before {
			continue
		}
		msg, err := cachedMessage(protocol.CommitKey{RepoURL: v.Edit.RepoURL, Hash: v.Edit.Hash})
		if err != nil {
			return nil, nil, nil, fmt.Errorf("read the version %s: %w", v.Edit.Hash, err)
		}
		if latest {
			current, latest = msg, false
		}
		if before {
			baseline = msg
			break
		}
	}
	return first, baseline, current, nil
}

// cachedMessage returns the parsed message of a cached commit, a message with no fields when it is no GitMsg message.
func cachedMessage(key protocol.CommitKey) (*protocol.Message, error) {
	c, err := cache.GetCommit(key)
	if err != nil {
		return nil, err
	}
	if msg := protocol.ParseMessage(c.Message); msg != nil {
		return msg, nil
	}
	return &protocol.Message{Header: protocol.Header{Fields: map[string]string{}}}, nil
}

// versionFields returns the fields of a version that an edit can change: its header fields with no edits, accepts or fixed field, and its subject and body.
func versionFields(msg *protocol.Message) map[string]string {
	out := map[string]string{}
	for k, v := range msg.Header.Fields {
		if k != "edits" && k != "accepts" && !slices.Contains(resolve.FixedFields, k) {
			out[k] = v
		}
	}
	out["subject"], out["body"] = protocol.SplitSubjectBody(msg.Content)
	return out
}

// inheritedReferences returns the fields of a proposal with each reference, and each element of a list of references, that has the text of the baseline in the form that names the repository of the owner: a text that the proposal did not change is no change.
func inheritedReferences(proposal, baseline map[string]string, ownerRepo protocol.RepoID) map[string]string {
	out := maps.Clone(proposal)
	for name, value := range proposal {
		switch name {
		case "milestone", "sprint", "parent", "root":
			if strings.TrimSpace(value) == strings.TrimSpace(baseline[name]) {
				out[name] = fullRef(value, ownerRepo)
			}
		case "base", "head":
			if strings.TrimSpace(value) == strings.TrimSpace(baseline[name]) {
				out[name] = fullBranch(value, ownerRepo)
			}
		case "blocks", "blocked-by", "related", "depends-on", "closes":
			inherited := resolve.Labels(baseline[name])
			entries := resolve.Labels(value)
			for i, ref := range entries {
				if slices.Contains(inherited, ref) {
					entries[i] = fullRef(ref, ownerRepo)
				}
			}
			out[name] = strings.Join(entries, ",")
		}
	}
	return out
}

// mergeFields returns the fields that the proposal changed against the baseline, the value of the proposal for each of them that differs from the current version, and each of them that the owner changed in another way after the baseline.
func mergeFields(proposal, baseline, current map[string]string, proposalRepo, ownerRepo protocol.RepoID) (changed []string, apply map[string]string, conflicts []string) {
	apply = map[string]string{}
	names := slices.Sorted(maps.Keys(proposal))
	for name := range baseline {
		if _, ok := proposal[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		proposed := valueKey(name, proposal[name], proposalRepo)
		base := valueKey(name, baseline[name], ownerRepo)
		if proposed == base {
			continue
		}
		changed = append(changed, name)
		now := valueKey(name, current[name], ownerRepo)
		switch {
		case proposed == now:
		case now != base:
			conflicts = append(conflicts, name)
		default:
			apply[name] = proposal[name]
		}
	}
	return changed, apply, conflicts
}

// valueKey returns the value of a field of a message of repo in a form that compares what it names: a state by resolve.ItemState, a list as a set, a person by resolve.PersonKey, a reference by resolve.RefKey and a branch by resolve.BranchTarget.
func valueKey(name, value string, repo protocol.RepoID) string {
	value = strings.TrimSpace(value)
	switch name {
	case "state":
		return resolve.ItemState(value)
	case "prerelease", "draft":
		if value != "true" {
			return ""
		}
	case "labels", "artifacts":
		return setKey(resolve.Labels(value), func(s string) string { return s })
	case "assignees", "reviewers":
		return setKey(resolve.Labels(value), resolve.PersonKey)
	case "milestone", "sprint", "parent", "root":
		return refKey(value, repo)
	case "blocks", "blocked-by", "related", "depends-on", "closes":
		return setKey(resolve.Labels(value), func(s string) string { return refKey(s, repo) })
	case "base", "head":
		if target, branch := resolve.BranchTarget(value, repo); branch != "" {
			return string(target) + "#branch:" + branch
		}
	}
	return value
}

// setKey returns the sorted keys of the entries of a list, each once.
func setKey(entries []string, key func(string) string) string {
	keys := make([]string, 0, len(entries))
	for _, e := range entries {
		keys = append(keys, key(e))
	}
	slices.Sort(keys)
	return strings.Join(slices.Compact(keys), ",")
}

// refKey returns the repository and the hash that a commit reference of a message of repo names, the text for a value that is no commit reference.
func refKey(value string, repo protocol.RepoID) string {
	if key, ok := resolve.RefKey(value, repo); ok {
		return string(key.RepoURL) + "#commit:" + key.Hash
	}
	return value
}

// fullRef returns a commit reference of a message of repo with the repository that it names, so the owner reads it as the proposer wrote it; a text that is no commit reference stays.
func fullRef(value string, repo protocol.RepoID) string {
	if key, ok := resolve.RefKey(strings.TrimSpace(value), repo); ok {
		return protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, key.Branch)
	}
	return value
}

// fullRefs applies fullRef to each entry of a list field.
func fullRefs(value string, repo protocol.RepoID) []string {
	refs := resolve.Labels(value)
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, fullRef(ref, repo))
	}
	return out
}

// fullBranch returns a base or head field of a message of repo as a branch reference with the repository that it names; a text that names no branch stays.
func fullBranch(value string, repo protocol.RepoID) string {
	if target, branch := resolve.BranchTarget(strings.TrimSpace(value), repo); branch != "" {
		return protocol.CreateRef(protocol.RefTypeBranch, branch, target, "")
	}
	return value
}
