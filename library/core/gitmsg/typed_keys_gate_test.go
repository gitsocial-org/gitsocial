// typed_keys_gate_test.go - The gate that holds the library to typed keys of a commit and of a row
package gitmsg

import (
	"flag"
	"go/ast"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

var updateTypedKeysTodo = flag.Bool("update-typed-keys", false, "write the list of the typed key violations of today")

const (
	typedKeysTodoFile = "testdata/typed-keys-todo.txt"
	cachePkg          = "library/core/cache"
)

// TestLibrary_typedKeys: each loose hash in a parameter or a named result, each new struct type with a repository field and a hash field, and each place outside the listed makers that makes a cache.RowKey, is on the sorted list, and each line of the list is a violation; -update-typed-keys writes the list.
func TestLibrary_typedKeys(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	used := map[string]bool{}
	var found []string
	for _, f := range files {
		found = append(found, typedKeyViolations(f, used)...)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for _, allowed := range []map[string]string{looseHashAllowed(), rowKeyWriters(), rowKeyFields()} {
		for key := range allowed {
			if !used[key] {
				t.Errorf("an entry of an allowed list is not in the code, remove it: %s", key)
			}
		}
	}
	frozen := keyStructsFrozen()
	if !slices.IsSorted(frozen) || len(slices.Compact(slices.Clone(frozen))) != len(frozen) {
		t.Errorf("the frozen list of key structs is not sorted or has a duplicate entry")
	}
	for _, key := range frozen {
		if !used[key] {
			t.Errorf("a struct of the frozen list is not in the code or has no repository and hash field, remove it: %s", key)
		}
	}
	if *updateTypedKeysTodo {
		if err := os.WriteFile(typedKeysTodoFile, []byte(strings.Join(found, "\n")+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", typedKeysTodoFile, err)
		}
		return
	}
	data, err := os.ReadFile(typedKeysTodoFile)
	if err != nil {
		t.Fatalf("read %s: %v", typedKeysTodoFile, err)
	}
	listed := slices.DeleteFunc(strings.Split(string(data), "\n"), func(line string) bool { return line == "" })
	if !slices.IsSorted(listed) || len(slices.Compact(slices.Clone(listed))) != len(listed) {
		t.Errorf("%s is not sorted or has a duplicate line", typedKeysTodoFile)
	}
	for _, v := range found {
		if !slices.Contains(listed, v) {
			t.Errorf("a new violation, not on %s: %s", typedKeysTodoFile, v)
		}
	}
	for _, line := range listed {
		if !slices.Contains(found, line) {
			t.Errorf("a line of %s is no longer a violation, remove it: %s", typedKeysTodoFile, line)
		}
	}
}

// keyPrefixes holds the prefixes, in lower case, that the code puts before hash for a commit of a role.
func keyPrefixes() []string {
	return []string{"", "canonical", "edit", "pr", "root", "ref", "parent", "original", "replyto", "target", "from", "to", "commit"}
}

// nameParts splits a name into its parts at each underscore, digit run and case boundary: commitSHA gives commit and SHA.
func nameParts(name string) []string {
	runes := []rune(name)
	var parts []string
	start := 0
	for i := 1; i <= len(runes); i++ {
		if i < len(runes) {
			prev, cur := runes[i-1], runes[i]
			next := rune(0)
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			split := cur == '_' || prev == '_' ||
				unicode.IsDigit(prev) != unicode.IsDigit(cur) ||
				unicode.IsLower(prev) && unicode.IsUpper(cur) ||
				unicode.IsUpper(prev) && unicode.IsUpper(cur) && unicode.IsLower(next)
			if !split {
				continue
			}
		}
		if part := strings.Trim(string(runes[start:i]), "_"); part != "" {
			parts = append(parts, part)
		}
		start = i
	}
	return parts
}

// isHashName reports if a name holds hash in any case, or has sha as a name part in any case.
func isHashName(name string) bool {
	if strings.Contains(strings.ToLower(name), "hash") {
		return true
	}
	return slices.ContainsFunc(nameParts(name), func(part string) bool { return strings.EqualFold(part, "sha") })
}

// isRoleHashName reports if a name is one of the hash names of a role, which the gate matches for any type.
func isRoleHashName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "sha" || lower == "hashprefix" || slices.ContainsFunc(keyPrefixes(), func(prefix string) bool { return lower == prefix+"hash" })
}

// isRepoName reports if a name holds url in any case, or has repo, repos, repository or repositories as a name part in any case.
func isRepoName(name string) bool {
	return strings.Contains(strings.ToLower(name), "url") || slices.ContainsFunc(nameParts(name), func(part string) bool {
		return slices.Contains([]string{"repo", "repos", "repository", "repositories"}, strings.ToLower(part))
	})
}

// isStringType reports if a type expression is the plain string type.
func isStringType(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "string"
}

// looseKeyNames returns the names of one parameter or result list that make it a loose key, or nil: a hash name, and with a repository name in the list also a string named prefix, id, h or commit.
func looseKeyNames(fields *ast.FieldList) []string {
	if fields == nil {
		return nil
	}
	hasRepo := slices.ContainsFunc(fields.List, func(field *ast.Field) bool {
		return slices.ContainsFunc(field.Names, func(name *ast.Ident) bool { return isRepoName(name.Name) })
	})
	var names []string
	hasHash := false
	for _, field := range fields.List {
		for _, name := range field.Names {
			lower := strings.ToLower(name.Name)
			switch {
			case isRoleHashName(name.Name), isStringType(field.Type) && isHashName(name.Name):
				hasHash = true
				names = append(names, name.Name)
			case hasRepo && isStringType(field.Type) && slices.Contains([]string{"prefix", "id", "h", "commit"}, lower):
				hasHash = true
				names = append(names, name.Name)
			case isRepoName(name.Name), strings.Contains(lower, "branch"):
				names = append(names, name.Name)
			}
		}
	}
	if !hasHash {
		return nil
	}
	return names
}

// typedKeysExcludedPackages holds each package whose hash and branch names are git objects, git branches or forge commits, not keys of the cache.
func typedKeysExcludedPackages() map[string]string {
	return map[string]string{
		"library/core/git":            "git operations on object names and git branch names",
		"library/core/objstore":       "the git objects and refs of a bucket",
		"library/core/identity/forge": "the commit API of a forge",
		"library/import/github":       "the commit API of GitHub",
		"library/core/site":           "the git objects of a bucket and the hash text of a page or a shard; the site does not read the cache",
	}
}

// looseHashAllowed holds each function of the other packages that takes or returns a hash by a loose name for a reason that stays, with the reason.
func looseHashAllowed() map[string]string {
	return map[string]string{
		"cli/gitsocial.newImportAvatarsCmd":                     "the forge commit of an author for an avatar lookup",
		"cli/gitsocial.notificationKey":                         "the event key of the read state, from a notification id",
		"library/core/cache.AnyItemCandidates":                  "the search of a user reference: a hash prefix in one repository or in each",
		"library/core/cache.EventStateMatch":                    "an SQL expression builder",
		"library/core/cache.ItemCandidates":                     "the search of a user reference: a hash prefix in one repository or in each",
		"library/core/cache.LiveBranch":                         "an SQL expression builder",
		"library/core/cache.LiveItemBranch":                     "an SQL expression builder",
		"library/core/cache.PageCursor":                         "a text format: the cursor of a list page, the timestamp and the hash of its last row",
		"library/core/cache.ReadStateJoin":                      "an SQL expression builder",
		"library/core/cache.compareVersions":                    "a pure comparison of two version hashes",
		"library/core/fetch.ancestorFirst":                      "a walk of the git commit graph",
		"library/core/fetch.codeHomes":                          "a walk of the git commit graph",
		"library/core/fetch.forkCodeRefspecs":                   "the hash of the URL of a fork, not of a commit",
		"library/core/fetch.syncForkDeclines":                   "the hash of the URL of a fork, not of a commit",
		"library/core/fetch.walkRegion":                         "a walk of the git commit graph",
		"library/core/gitmsg.UserRef":                           "the search of a user reference: a hash prefix in one repository or in each",
		"library/core/gitmsg.userRefParts":                      "a text format: the repository part and the hash prefix of a user reference",
		"library/core/identity.SignerKeyNow":                    "a forge call for the verification of a commit",
		"library/core/identity.itemMarks":                       "the attested email of a version of one item, by the hash of its entry",
		"library/core/identity.VerifyBinding":                   "a forge call for the verification of a commit",
		"library/core/identity.tryForgeAPI":                     "a forge call for the verification of a commit",
		"library/core/notifications.MarkAsRead":                 "the event key of the read state",
		"library/core/notifications.MarkAsUnread":               "the event key of the read state",
		"library/core/protocol.CommitURL":                       "a text format: the web link of a commit",
		"library/core/protocol.NormalizeHash":                   "a text format: the hash text alone",
		"library/core/protocol.ValidateHash":                    "a text format: the hash text alone",
		"library/core/resolve.LaterVersion":                     "a pure comparison of two version hashes",
		"library/core/resolve.Marks":                            "a pure rule: the attested email of a version of one item, by the hash of its entry",
		"library/extensions/memo.memoItemByRef":                 "the search of a user reference: a hash prefix in one repository or in each",
		"library/extensions/pm.pmItemByRef":                     "the search of a user reference: a hash prefix in one repository or in each",
		"library/extensions/release.releaseItemByRef":           "the search of a user reference: a hash prefix in one repository or in each",
		"library/extensions/review.isNotificationRead":          "the event key of the read state",
		"library/extensions/review.reviewItemByRef":             "the search of a user reference: a hash prefix in one repository or in each",
		"library/extensions/social.nullKey":                     "a scan of the three nullable columns of a stored reference",
		"library/extensions/social.socialItemByRef":             "the search of a user reference: a hash prefix in one repository or in each",
		"library/import.AvatarOptions":                          "the forge commit of an author for an avatar lookup",
		"library/import.collectAvatarAuthors":                   "the forge commit of an author for an avatar lookup",
		"library/import.editTime":                               "the hash text of an imported item in the mapping, made a commit key of the workspace",
		"library/import.ensureCommitPresent":                    "a git fetch of a commit object",
		"library/import.itemRef":                                "a text format: the reference that a writer reads for a hash text",
		"library/import.shortSHA":                               "a text format: the hash text alone",
		"library/tui/tuicore.BuildRef":                          "a text format: the short reference of a card",
		"library/tui/tuicore.MarkReadFunc":                      "the event key of the read state",
		"library/tui/tuicore.MarkUnreadFunc":                    "the event key of the read state",
		"library/tui/tuicore.buildRef":                          "a text format: the short reference of a card",
		"library/tui/tuiviews.NotificationsView.MarkReadByHash": "the event key of the read state",
	}
}

// keyStructsFrozen holds, sorted, each struct type that has a repository field and a hash field today; a new one is a violation.
func keyStructsFrozen() []string {
	return []string{
		"library/core/cache.Commit",
		"library/core/cache.ExtensionHit",
		"library/core/cache.ExternalRepoList",
		"library/core/cache.LatestVersionResult",
		"library/core/cache.ReconcileVersions.pendingVersion",
		"library/core/cache.ResolvedMeta",
		"library/core/cache.RowKey",
		"library/core/cache.TrailerRef",
		"library/core/cache.Version",
		"library/core/cache.VirtualCommit",
		"library/core/cache.editVersion",
		"library/core/gitmsg.MessageVersion",
		"library/core/identity.VerifyCandidate",
		"library/core/notifications.DesktopMessage",
		"library/core/notifications.EditNotification",
		"library/core/notifications.Notification",
		"library/core/notifications.onePerKey.key",
		"library/core/protocol.CommitKey",
		"library/core/protocol.ResolvedRef",
		"library/core/search.GroupedItem",
		"library/core/search.Item",
		"library/core/search.Params",
		"library/core/search.parsedQuery",
		"library/core/search.searchQuery",
		"library/extensions/memo.MemoItem",
		"library/extensions/memo.MemoNotification",
		"library/extensions/pm.PMItem",
		"library/extensions/pm.PMNotification",
		"library/extensions/release.ReleaseItem",
		"library/extensions/release.ReleaseNotification",
		"library/extensions/review.GetPRVersions.rawVersion",
		"library/extensions/review.PRKey",
		"library/extensions/review.PRVersion",
		"library/extensions/review.ReviewItem",
		"library/extensions/review.ReviewNotification",
		"library/extensions/review.prTarget",
		"library/extensions/social.Display",
		"library/extensions/social.LogEntry",
		"library/extensions/social.Notification",
		"library/extensions/social.Post",
		"library/extensions/social.SocialItem",
		"library/import.ImportPR",
		"library/import.avatarAuthor",
		"library/proposals.Outcome",
		"library/tui/tuicore.NotificationMeta",
		"library/tui/tuisocial.clickResolvedMsg",
	}
}

// rowKeyWriters holds each function that can make a cache.RowKey, with its reason: the cache from a row that it read or wrote, a fetch processor, a local writer, or the row key of an item row.
func rowKeyWriters() map[string]string {
	return map[string]string{
		"library/core/cache.LiveRow":                      "the cache: the live row that it read, or the zero key with false for a commit with no row",
		"library/core/cache.ReconcileVersions":            "the cache: the row of an edit that it read",
		"library/core/cache.applyEditToCanonical":         "the cache: each row of a canonical that it read",
		"library/core/cache.insertCommitsTxn":             "the cache: the row of a commit that it inserts",
		"library/core/cache.rebuildExtensionLinks":        "the cache: each extension row of a canonical that it read",
		"library/extensions/memo.CreateMemo":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/memo.EditMemo":                "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/memo.PromoteMemo":             "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/memo.RetractMemo":             "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/memo.processMemoCommit":       "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/memo.rowKeyOf":                "the row key of a memo item row",
		"library/extensions/pm.CreateIssue":               "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.CreateMilestone":           "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.CreateSprint":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.ProcessWorkspaceBatch":     "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/pm.RetractIssue":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.RetractMilestone":          "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.RetractSprint":             "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.UpdateIssue":               "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.UpdateMilestone":           "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.UpdateSprint":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/pm.buildPMItem":               "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/pm.currentSource":             "the zero key with false: no row",
		"library/extensions/pm.processPMCommit":           "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/pm.rowKeyOf":                  "the row key of a PM item row",
		"library/extensions/release.CreateRelease":        "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/release.EditRelease":          "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/release.RetractRelease":       "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/release.processReleaseCommit": "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/release.rowKeyOf":             "the row key of a release item row",
		"library/extensions/review.CreateFeedback":        "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.CreatePR":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.RetractFeedback":       "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.RetractPR":             "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.UpdateFeedback":        "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.UpdatePR":              "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.buildReviewItem":       "a fetch processor: the row of a fetched commit under its branch",
		"library/extensions/review.homeForkPR":            "a local writer: the row of the commit that it wrote, under its branch",
		"library/extensions/review.rowKeyOf":              "the row key of a review item row",
		"library/extensions/social.rowKeyOf":              "the row key of a social item row",
		"library/extensions/social.upgradeVirtualItem":    "a fetch processor: the row of a fetched commit under its branch",
		"library/tui/tuicore.MessageVersionItem.Row":      "the row of a version that gitmsg.GetHistory read from the cache, or cache.LiveRow",
		"library/tui/tuireview.prVersionItem.Row":         "the row of a version that review.GetPRVersions read from the cache, or cache.LiveRow",
		"library/tui/tuisocial.postVersionItem.Row":       "the row of a version that social.GetEditHistoryPosts read through gitmsg.GetHistory, or cache.LiveRow",
	}
}

// rowKeyFields holds each struct field of type cache.RowKey, with its reason: the field holds a row that a reader read or a writer made.
func rowKeyFields() map[string]string {
	return map[string]string{
		"library/extensions/pm.Link.From": "the source row of a link, scanned from a row of pm_links",
	}
}

// isRowKeyType reports if a type expression is cache.RowKey, or RowKey inside core/cache.
func isRowKeyType(f gateFile, expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		return ok && f.imports[x.Name] == cachePkg && e.Sel.Name == "RowKey"
	case *ast.Ident:
		return f.pkg == cachePkg && e.Name == "RowKey"
	}
	return false
}

// holdsRowKey reports if a type expression is cache.RowKey, a pointer to it, or a slice, an array or a map with it as element or key.
func holdsRowKey(f gateFile, expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return holdsRowKey(f, e.X)
	case *ast.ArrayType:
		return holdsRowKey(f, e.Elt)
	case *ast.MapType:
		return holdsRowKey(f, e.Key) || holdsRowKey(f, e.Value)
	}
	return isRowKeyType(f, expr)
}

// keyFields returns the repository and hash fields of a struct by name, with an embedded protocol.CommitKey as both, or nil when it lacks one of the two.
func keyFields(st *ast.StructType) []string {
	var repos, hashes []string
	for _, field := range st.Fields.List {
		if sel, ok := field.Type.(*ast.SelectorExpr); ok && len(field.Names) == 0 && sel.Sel.Name == "CommitKey" {
			repos, hashes = append(repos, "CommitKey"), append(hashes, "CommitKey")
		}
		for _, name := range field.Names {
			if isRepoName(name.Name) {
				repos = append(repos, name.Name)
			}
			if isRoleHashName(name.Name) || isStringType(field.Type) && isHashName(name.Name) {
				hashes = append(hashes, name.Name)
			}
		}
	}
	if repos == nil || hashes == nil {
		return nil
	}
	return slices.Compact(append(repos, hashes...))
}

// typedKeyViolations returns one line for each violation of the typed key rules in one parsed file, and marks each allowed or frozen entry that it uses.
func typedKeyViolations(f gateFile, used map[string]bool) []string {
	if _, ok := typedKeysExcludedPackages()[f.pkg]; ok {
		return nil
	}
	var out []string
	checkFunc := func(owner string, ft *ast.FuncType) {
		names := looseKeyNames(ft.Params)
		if results := looseKeyNames(ft.Results); results != nil {
			names = append(names, "returns "+strings.Join(results, ","))
		}
		if names == nil {
			return
		}
		key := f.pkg + "." + owner
		if _, ok := looseHashAllowed()[key]; ok {
			used[key] = true
			return
		}
		out = append(out, "1 "+key+" "+strings.Join(names, ","))
	}
	makesRowKey := func(owner string) {
		key := f.pkg + "." + owner
		if _, ok := rowKeyWriters()[key]; ok {
			used[key] = true
			return
		}
		out = append(out, "2 "+key+" cache.RowKey")
	}
	checkStruct := func(name string, st *ast.StructType) {
		key := f.pkg + "." + name
		for _, field := range st.Fields.List {
			if !holdsRowKey(f, field.Type) {
				continue
			}
			fieldNames := []string{"RowKey"}
			if len(field.Names) > 0 {
				fieldNames = nil
				for _, n := range field.Names {
					fieldNames = append(fieldNames, n.Name)
				}
			}
			for _, n := range fieldNames {
				if _, ok := rowKeyFields()[key+"."+n]; ok {
					used[key+"."+n] = true
					continue
				}
				out = append(out, "2 "+key+"."+n+" cache.RowKey field")
			}
		}
		fields := keyFields(st)
		if fields == nil {
			return
		}
		if slices.Contains(keyStructsFrozen(), key) {
			used[key] = true
			return
		}
		out = append(out, "3 "+key+" "+strings.Join(fields, ","))
	}
	var walk func(owner string, node ast.Node)
	walk = func(owner string, node ast.Node) {
		ast.Inspect(node, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.InterfaceType:
				for _, method := range n.Methods.List {
					if len(method.Names) > 0 {
						walk(owner+"."+method.Names[0].Name, method.Type)
					}
				}
				return false
			case *ast.TypeSpec:
				if st, ok := n.Type.(*ast.StructType); ok {
					checkStruct(owner+"."+n.Name.Name, st)
					for _, field := range st.Fields.List {
						walk(owner+"."+n.Name.Name, field.Type)
					}
					return false
				}
			case *ast.StructType:
				checkStruct(owner, n)
			case *ast.FuncType:
				checkFunc(owner, n)
				if n.Results != nil && slices.ContainsFunc(n.Results.List, func(field *ast.Field) bool {
					return len(field.Names) > 0 && isRowKeyType(f, field.Type)
				}) {
					makesRowKey(owner)
				}
			case *ast.ValueSpec:
				if n.Type != nil && len(n.Values) == 0 && isRowKeyType(f, n.Type) {
					makesRowKey(owner)
				}
			case *ast.CallExpr:
				if isRowKeyType(f, n.Fun) {
					makesRowKey(owner)
				}
				if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 && isRowKeyType(f, n.Args[0]) {
					makesRowKey(owner)
				}
			case *ast.CompositeLit:
				if n.Type != nil && holdsRowKey(f, n.Type) {
					makesRowKey(owner)
				}
			}
			return true
		})
	}
	for _, decl := range f.ast.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			walk(funcName(d, f.name), d)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					walk(s.Name.Name, s.Type)
				case *ast.ValueSpec:
					walk(s.Names[0].Name, s)
				}
			}
		}
	}
	return out
}
