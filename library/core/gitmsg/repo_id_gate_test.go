// repo_id_gate_test.go - The gate that holds each identity of a repository to the type protocol.RepoID
package gitmsg

import (
	"flag"
	"go/ast"
	"os"
	"slices"
	"strings"
	"testing"
)

var updateRepoIDTodo = flag.Bool("update-repo-id", false, "write the list of the repository identity violations of today")

const repoIDTodoFile = "testdata/repo-id-todo.txt"

// TestLibrary_repoIDKeys: each plain string with a repository name, each conversion to protocol.RepoID outside the listed readers, each protocol.NormalizeURL of a converted value and each string of a new identity is on the sorted list, and each line of the list is a violation; -update-repo-id writes the list.
func TestLibrary_repoIDKeys(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	used := map[string]bool{}
	var found []string
	for _, f := range files {
		found = append(found, repoIDViolations(f, used)...)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for _, allowed := range []map[string]string{repoIDExcludedOwners(), repoIDReaders(), renormalizeAllowed()} {
		for key := range allowed {
			if !used[key] {
				t.Errorf("an entry of an allowed list is not in the code, remove it: %s", key)
			}
		}
	}
	compareTodoList(t, repoIDTodoFile, found, *updateRepoIDTodo)
}

// compareTodoList writes the violations to the list file when update is set, else fails on each violation that is not listed and each listed line that is no violation.
func compareTodoList(t *testing.T, file string, found []string, update bool) {
	t.Helper()
	if update {
		if err := os.WriteFile(file, []byte(strings.Join(found, "\n")+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	listed := slices.DeleteFunc(strings.Split(string(data), "\n"), func(line string) bool { return line == "" })
	if !slices.IsSorted(listed) || len(slices.Compact(slices.Clone(listed))) != len(listed) {
		t.Errorf("%s is not sorted or has a duplicate line", file)
	}
	for _, v := range found {
		if !slices.Contains(listed, v) {
			t.Errorf("a new violation, not on %s: %s", file, v)
		}
	}
	for _, line := range listed {
		if !slices.Contains(found, line) {
			t.Errorf("a line of %s is no longer a violation, remove it: %s", file, line)
		}
	}
}

// repoIDExcludedPackages holds each package whose URL names are not identities of a repository, with the reason; rule 1 skips it.
func repoIDExcludedPackages() map[string]string {
	return map[string]string{
		"cli/gitsocial-notifier":             "the web link that a click on a desktop message opens",
		"library/core/git":                   "the URLs that git gets and the git config holds",
		"library/core/identity/forge":        "the API and repository texts of a forge",
		"library/core/notifications/desktop": "the web link that a click on a desktop message opens",
		"library/core/objstore":              "the s3 URLs of a bucket and of the upstream of a thin fork",
		"library/import/github":              "the API and repository texts of GitHub",
		"library/import/gitlab":              "the API and repository texts of GitLab",
	}
}

// repoIDExcludedOwners holds each function or type, or one name of it after a space, whose URL names are not identities of a repository, with the reason.
func repoIDExcludedOwners() map[string]string {
	return map[string]string{
		"cli/gitsocial.applyServeEnv":                                 "the s3 URL of the bucket",
		"cli/gitsocial.classifyMirrorArgs":                            "the typed forge and s3 URLs of a mirror",
		"cli/gitsocial.cloneDir":                                      "the typed URL of a clone, an address that git gets as typed",
		"cli/gitsocial.cloneRepo":                                     "the typed URL of a clone, an address that git gets as typed",
		"cli/gitsocial.createAdapter":                                 "the texts that a forge adapter takes",
		"cli/gitsocial.ensureUpstreamRemote":                          "the URL of a git remote, an address that git gets as typed",
		"cli/gitsocial.findMatchingS3Remote":                          "the s3 URL grammar",
		"cli/gitsocial.forkOnForge":                                   "the URLs of a fork on a forge, addresses that git gets as typed",
		"cli/gitsocial.forkOnGitHub":                                  "the URLs of a fork on a forge, addresses that git gets as typed",
		"cli/gitsocial.forkOnGitLab":                                  "the URLs of a fork on a forge, addresses that git gets as typed",
		"cli/gitsocial.forkWebURL":                                    "a web link of the fork page of a forge",
		"cli/gitsocial.importFlags":                                   "the API URL of a forge",
		"cli/gitsocial.mirrorFlags":                                   "the typed URLs of a mirror",
		"cli/gitsocial.mirrorPlan":                                    "the typed forge URL of a mirror for the JSON plan",
		"cli/gitsocial.mirrorTarget":                                  "the typed URL of a mirror target",
		"cli/gitsocial.newImportAvatarsCmd":                           "the web links of the items on the forge",
		"cli/gitsocial.printManualForkInstructions":                   "the typed URL of an upstream for an output",
		"cli/gitsocial.printMirrorPlan":                               "the typed forge URL of a mirror for an output",
		"cli/gitsocial.printMirrorReport":                             "the web URL of a mirror for an output",
		"cli/gitsocial.recordThinRelationship":                        "the s3 URL of the upstream of a thin fork",
		"cli/gitsocial.resolveForkDestination":                        "the typed URL of an upstream",
		"cli/gitsocial.resolveMirrorTargets":                          "the s3 URL of the bucket",
		"cli/gitsocial.resolveMirrorWorkspace":                        "the typed forge URL of a mirror",
		"cli/gitsocial.resolveMirroredWorkspace":                      "the typed forge URL of a mirror",
		"cli/gitsocial.runMirrorImport":                               "the typed forge URL of a mirror, which it reads as an identity",
		"cli/gitsocial.serveBanner":                                   "the HTTP URL of a serve",
		"cli/gitsocial.serveConfigPairs":                              "the s3 URL of the bucket",
		"cli/gitsocial.statusData Repository":                         "the address of the origin for an output",
		"cli/gitsocial.wireForkRemotes":                               "the URL of a git remote, an address that git gets as typed",
		"cli/gitsocial.writeServeURL":                                 "the HTTP URL of a serve",
		"library/client.PublishSite":                                  "the s3 URL of the bucket",
		"library/client.ServeURLEntry":                                "an HTTP URL of a webhook or of a serve",
		"library/client.postJSON":                                     "an HTTP URL of a webhook or of a serve",
		"library/client.postWebhook":                                  "an HTTP URL of a webhook or of a serve",
		"library/client.postWithRetry":                                "an HTTP URL of a webhook or of a serve",
		"library/client.rebuildSite":                                  "the s3 URL of the bucket",
		"library/client.sendClaimed":                                  "an HTTP URL of a webhook or of a serve",
		"library/client.serveAnswers":                                 "an HTTP URL of a webhook or of a serve",
		"library/core/cache.RepositoryInfo URL":                       "the name of a storage directory",
		"library/core/gitmsg.ListData":                                "the member texts of a list in their stored form",
		"library/core/gitmsg.PushResult":                              "the address of a remote for an output",
		"library/core/identity.DNSIdentity":                           "a text of a DNS identity document",
		"library/core/identity.ResolvedIdentity":                      "a text of a DNS identity document",
		"library/core/identity.dnsResponse":                           "the local parts of a DNS identity document",
		"library/core/notifications.DesktopMessage URL":               "the web link that a click opens",
		"library/core/notifications.DesktopMessages summaryURL":       "the web link that a click opens",
		"library/core/notifications.summaryMessage":                   "the web link that a click opens",
		"library/core/protocol.BranchURL":                             "a web link from any URL text of a repository",
		"library/core/protocol.CommitURL":                             "a web link from any URL text of a repository",
		"library/core/protocol.DetectHost":                            "the host of any URL text",
		"library/core/protocol.ExtractDomain":                         "the host of any URL text",
		"library/core/protocol.FileURL":                               "a web link from any URL text of a repository",
		"library/core/protocol.GetDisplayName":                        "a display text of any URL text",
		"library/core/protocol.GetFullDisplayName":                    "a display text of any URL text",
		"library/core/protocol.NormalizeURL":                          "the one maker of an identity reads a text",
		"library/core/protocol.Origin":                                "the web link of an item on its source platform",
		"library/core/protocol.ParseRepo":                             "the owner and the name of any URL text",
		"library/core/protocol.RepoInfo":                              "the name of a repository on its host",
		"library/core/protocol.ResolveS3URL":                          "the s3 URL grammar",
		"library/core/protocol.WithoutUserInformation":                "an output text",
		"library/core/protocol.normalizeS3URL":                        "the s3 URL grammar",
		"library/core/protocol.s3URLNamesBucket":                      "the s3 URL grammar",
		"library/core/site.Rebuild":                                   "the s3 URL of the bucket",
		"library/core/site.SiteCustomization":                         "the site settings: its web URL and a flag",
		"library/core/site.WriteSiteStats":                            "the s3 URL of the bucket",
		"library/core/site.sitePageSite":                              "the web URL of the site",
		"library/core/search.parsedQuery Repo":                        "the typed text of a repo: filter, which gitmsg.RepositoryOfText reads",
		"library/extensions/release.ArtifactPushResult BaseURL":       "the download URL of the artifacts of a release",
		"library/extensions/release.CreateReleaseOptions ArtifactURL": "the download URL of the artifacts of a release",
		"library/extensions/release.EditReleaseOptions ArtifactURL":   "the download URL of the artifacts of a release",
		"library/extensions/release.assetFieldsError artifactURL":     "the download URL of the artifacts of a release",
		"library/extensions/release.GetSBOMRaw artifactURL":           "the download URL of the artifacts of a release",
		"library/extensions/release.GetSBOMSummary artifactURL":       "the download URL of the artifacts of a release",
		"library/extensions/release.Release ArtifactURL":              "the download URL of the artifacts of a release",
		"library/extensions/release.ReleaseItem ArtifactURL":          "the download URL of the artifacts of a release",
		"library/extensions/release.exportExternalArtifact":           "the download URL of the artifacts of a release",
		"library/extensions/release.fetchSBOMHTTP":                    "the download URL of the artifacts of a release",
		"library/extensions/release.readSBOM artifactURL":             "the download URL of the artifacts of a release",
		"library/extensions/release.setRecordArtifactURL baseURL":     "the download URL of the artifacts of a release",
		"library/extensions/social.List Repositories":                 "the member texts of a list in their stored form",
		"library/extensions/social.LogEntry Repository":               "the name of the git remote of a log line",
		"library/import.AvatarOptions RemoteURL":                      "the s3 URL of the bucket of the avatar store",
		"library/import.AvatarOptions originURLs":                     "the web links of the items on the forge",
		"library/import.FetchOptions Repo":                            "the name of the repository on the forge",
		"library/import.ImportPR HeadRepo":                            "the URL of a fork as the forge gives it",
		"library/import.ImportRelease ArtifactURL":                    "the download URL of the artifacts of a release",
		"library/import.ProbeHost":                                    "the API URL of a forge",
		"library/import.ReviewPlan Forks":                             "the URLs of the forks as the forge gives them, a typed text for gitmsg.AddForks",
		"library/import.avatarAuthor":                                 "the web links of the items on the forge",
		"library/import.collectAvatarAuthors":                         "the web links of the items on the forge",
		"library/import.openAvatarBucket":                             "the s3 URL of the bucket of the avatar store",
		"library/import.reverseMapOriginURL":                          "the web link of an item on the forge",
		"library/tui.Host.SetImportingInfo":                           "a display text of the import in the footer",
		"library/tui.buildImportConfirmPrompt":                        "a display text of the import in a prompt",
		"library/tui.createImportAdapter":                             "the texts that a forge adapter takes",
		"library/tui.openBrowser":                                     "a web link for a browser",
		"library/tui.pushRemoteHost":                                  "the address of a git remote for an output",
		"library/tui.pushTargetLabel":                                 "the address of a git remote for an output",
		"library/tui/tuicore.AnchorCollector.MarkLink":                "a web link in content",
		"library/tui/tuicore.Hyperlink":                               "a web link in content",
		"library/tui/tuicore.State ImportRepoURL":                     "a display text of the import in the footer",
		"library/tui/tuicore.bodyTokens":                              "the web links in content",
		"library/tui/tuicore.isLocalPath":                             "a web link in content",
		"library/tui/tuicore.mdImage":                                 "a web link in content",
		"library/tui/tuicore.mdLink":                                  "a web link in content",
		"library/tui/tuicore.renderImportingFooter":                   "a display text of the import in the footer",
		"library/tui/tuicore.resolveContentURL rawURL":                "a web link in content",
		"library/tui/tuicore.restoreURLs":                             "the web links in content",
		"library/tui/tuicore.shortRepo":                               "a display text of any URL text",
		"library/tui/tuimemo.inheritsView addURL":                     "the typed text of the add field",
		"library/tui/tuirelease.releaseFormData ArtifactURL":          "the download URL of the artifacts of a release",
		"library/tui/tuisocial.RepoFetchedAfterAddMsg RepoURL":        "the member text of a list add",
		"library/tui/tuisocial.listReposView repos":                   "the member texts of a list in their stored form",
		"library/tui/tuisocial.listReposView.addRepo":                 "the typed text of a list add",
		"library/tui/tuisocial.listReposView.removeRepo":              "the member text of a list remove",
		"library/tui/tuisocial.repoAddedMsg RepoURL":                  "the member text of a list add, or the typed text when it failed",
		"library/tui/tuisocial.repoRemovedMsg RepoURL":                "the member text of a list remove",
		"library/tui/tuisocial.repositoryView originURL":              "the address of the origin for an output",
		"library/tui/tuisocial.repositoryView url":                    "the display text: the address of the origin, or the identity of the route",
		"library/tui/tuiviews.ForksView addURL":                       "the typed text of the add field",
		"library/tui/tuiviews.ForksView.Render.forkRow":               "a display text of a fork",
		"library/tui/tuiviews.shortRepoName":                          "a display text of any URL text",
	}
}

// repoIDReaders holds each function that converts a text to protocol.RepoID, with the store of identities that the text comes from.
func repoIDReaders() map[string]string {
	return map[string]string{
		"library/core/gitmsg.ReadWorkspace":           "the identity local:<root> of a workspace with no remote",
		"library/core/protocol.NormalizeURL":          "the one maker of an identity from a text",
		"library/core/settings.oldIdentityRule":       "the identity by the rule before the user information left it, for the one-time move",
		"library/core/settings.personalObject":        "a key of a settings map, an identity by its writer, after identityKeys",
		"library/extensions/memo.LocalRepoURL":        "the identity local:<path> of a memo tier repository",
		"library/extensions/memo.Memo.MarshalJSON":    "the tilde form of a local identity, written only into the JSON copy",
		"library/extensions/memo.SessionWorkspaceURL": "the identity of the workspace that EnsureSessionRepo stores in the git config of a session repository",
		"library/extensions/pm.setItemRefs":           "the nullable repository column of a reference, scanned in one array with its hash and branch",
		"library/tui/tuicore.Location.RepoParam":      "a route parameter that a Loc function wrote from an identity",
	}
}

// renormalizeAllowed holds each function that gives protocol.NormalizeURL a converted value that is not an identity, with the reason.
func renormalizeAllowed() map[string]string {
	return map[string]string{
		"library/core/protocol.IdentityOf": "the identity of an address",
	}
}

// isRepoIDName reports if a name is a repository name of isRepoName, or has identity, identities, fork or forks as a name part in any case; a name whose last part is dir, path, root, name or expr names a directory, a display text or an SQL expression.
func isRepoIDName(name string) bool {
	parts := nameParts(name)
	if len(parts) > 1 && slices.Contains([]string{"dir", "path", "root", "name", "expr"}, strings.ToLower(parts[len(parts)-1])) {
		return false
	}
	return isRepoName(name) || slices.ContainsFunc(parts, func(part string) bool {
		return slices.Contains([]string{"identity", "identities", "fork", "forks"}, strings.ToLower(part))
	})
}

// isLooseIDType reports if a type expression is string, a pointer to it, a slice or variadic of it, or a map with it as key.
func isLooseIDType(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return isStringType(e.X)
	case *ast.ArrayType:
		return isStringType(e.Elt)
	case *ast.Ellipsis:
		return isStringType(e.Elt)
	case *ast.MapType:
		return isStringType(e.Key)
	}
	return isStringType(expr)
}

// isConversion reports whether an expression is a call of a plain identifier with one argument, such as string(x).
func isConversion(expr ast.Expr, name string) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	return ok && id.Name == name
}

// repoIDCall reports whether an expression is a call of the named function or type of core/protocol, also inside core/protocol.
func repoIDCall(f gateFile, expr ast.Expr, name string) bool {
	if f.pkg == protocolPkg {
		call, ok := ast.Unparen(expr).(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := ast.Unparen(call.Fun).(*ast.Ident)
		return ok && id.Name == name
	}
	return protocolCall(f, expr, name)
}

// repoIDViolations returns one line for each violation of the identity rules in one parsed file, and marks each allowed entry that it uses.
// Not seen: an unnamed result, a nested slice, a map value, a local variable; an alias, a generic or pointer conversion, a parse into the type; rules 3 and 4 through a variable.
func repoIDViolations(f gateFile, used map[string]bool) []string {
	_, excluded := repoIDExcludedPackages()[f.pkg]
	var out []string
	looseFields := func(owner string, fields *ast.FieldList) {
		if fields == nil || excluded {
			return
		}
		key := f.pkg + "." + owner
		for _, field := range fields.List {
			if !isLooseIDType(field.Type) {
				continue
			}
			for _, name := range field.Names {
				if !isRepoIDName(name.Name) {
					continue
				}
				if _, ok := repoIDExcludedOwners()[key]; ok {
					used[key] = true
					continue
				}
				if _, ok := repoIDExcludedOwners()[key+" "+name.Name]; ok {
					used[key+" "+name.Name] = true
					continue
				}
				out = append(out, "1 "+key+" "+name.Name)
			}
		}
	}
	allowedCall := func(rule, owner string, allowed map[string]string) {
		key := f.pkg + "." + owner
		if _, ok := allowed[key]; ok {
			used[key] = true
			return
		}
		out = append(out, rule+" "+key)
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
				walk(owner+"."+n.Name.Name, n.Type)
				return false
			case *ast.StructType:
				looseFields(owner, n.Fields)
			case *ast.FuncType:
				looseFields(owner, n.Params)
				looseFields(owner, n.Results)
			case *ast.CallExpr:
				switch {
				case repoIDCall(f, n, "RepoID"):
					allowedCall("2", owner, repoIDReaders())
				case repoIDCall(f, n, "NormalizeURL") && len(n.Args) == 1 && isConversion(n.Args[0], "string"):
					allowedCall("3", owner, renormalizeAllowed())
				case isConversion(n, "string") && (repoIDCall(f, n.Args[0], "NormalizeURL") || repoIDCall(f, n.Args[0], "IdentityOf")):
					out = append(out, "4 "+f.pkg+"."+owner)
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
