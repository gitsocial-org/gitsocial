// git_reader_gate_test.go - The gates that hold a fact that git gives to one reader of core/git
package gitmsg

import (
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// literalPlaces gives, for each of the texts, each <package>/<file>:<function> of the non-test Go files of the library and the CLI that has it as a string literal, and for each of the names each one that has it as an identifier.
func literalPlaces(t *testing.T, names []string, texts ...string) map[string][]string {
	t.Helper()
	places := map[string][]string{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if text, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(texts, text) {
						places[text] = append(places[text], f.pkg+"/"+f.name+":"+owner)
					}
				}
				if id, ok := n.(*ast.Ident); ok && slices.Contains(names, id.Name) {
					places[id.Name] = append(places[id.Name], f.pkg+"/"+f.name+":"+owner)
				}
				return true
			})
		}
	}
	return places
}

// TestLibrary_oneGitDirReader: in the non-test source of the library and the CLI, only git.AbsoluteGitDir has the literal --absolute-git-dir, only git.IsRepository has --git-dir, and only the LFS store reader git.commonGitDir and gitmsg.readRoot have --git-common-dir.
func TestLibrary_oneGitDirReader(t *testing.T) {
	places := literalPlaces(t, nil, "--absolute-git-dir", "--git-dir", "--git-common-dir")
	for flag, c := range map[string]struct {
		want []string
		hint string
	}{
		"--absolute-git-dir": {[]string{gitPkg + "/operations.go:AbsoluteGitDir"}, "read the git directory with git.AbsoluteGitDir"},
		"--git-dir":          {[]string{gitPkg + "/operations.go:IsRepository"}, "read the git directory with git.AbsoluteGitDir, or a repository with git.IsRepository"},
		"--git-common-dir":   {[]string{gitPkg + "/lfs.go:commonGitDir", gitmsgPkg + "/workspace.go:readRoot"}, "read the common git directory from ws.CommonDir"},
	} {
		if got := places[flag]; !slices.Equal(got, c.want) {
			t.Errorf("%s is at %v, want only %v: %s", flag, got, c.want, c.hint)
		}
	}
}

// TestLibrary_oneAncestorCheck: in the non-test source of the library and the CLI, only git.IsAncestor and the git process of core/objstore/helper_push.go have the literal --is-ancestor.
func TestLibrary_oneAncestorCheck(t *testing.T) {
	want := []string{gitPkg + "/operations.go:IsAncestor", "library/core/objstore/helper_push.go:isAncestor"}
	if got := literalPlaces(t, nil, "--is-ancestor")["--is-ancestor"]; !slices.Equal(got, want) {
		t.Errorf("--is-ancestor is at %v, want only %v: check an ancestor with git.IsAncestor", got, want)
	}
}

// TestLibrary_oneRemoteReader: in the non-test source of the library and the CLI, git.ParseRemotes reads the remotes: no literal get-url or -v, the .url suffix only in ParseRemotes, the serve remote and the git process of core/objstore, no remote.origin.url, remote.upstream.url only in two reads of one fixed key, the pattern of the remote keys only in git.RemoteKeysPattern, and the names RemoteKeysPattern and ParseRemotes only in git.ListRemotes and gitmsg.readRemotesAndEmail; a key that Sprintf joins passes.
func TestLibrary_oneRemoteReader(t *testing.T) {
	places := literalPlaces(t, []string{"RemoteKeysPattern", "ParseRemotes"}, "get-url", "-v", ".url", "remote.origin.url", "remote.upstream.url", git.RemoteKeysPattern)
	for text, c := range map[string]struct {
		want []string
		hint string
	}{
		"get-url":             {nil, "read the URL of a remote with git.RemoteURL"},
		"-v":                  {nil, "list the remotes with git.ListRemotes"},
		".url":                {[]string{"cli/gitsocial/serve.go:serveConfigPairs", gitPkg + "/remotes.go:ParseRemotes", "library/core/objstore/thin.go:ensureUpstreamLocal", "library/core/objstore/thin.go:ensureUpstreamLocal"}, "read the URL of a remote with git.RemoteURL"},
		"remote.origin.url":   {nil, "read the URL of origin with git.RemoteURL"},
		"remote.upstream.url": {[]string{"cli/gitsocial/clone.go:ensureUpstreamRemote", "cli/gitsocial/clone.go:ensureUpstreamRemote", "library/core/storage/repo.go:FitFilter"}, "read the URL of upstream with git.RemoteURL"},
		git.RemoteKeysPattern: {[]string{gitPkg + "/remotes.go:"}, "read the remote keys with git.RemoteKeysPattern"},
		"RemoteKeysPattern":   {[]string{gitPkg + "/remotes.go:", gitPkg + "/remotes.go:ListRemotes", "library/core/gitmsg/workspace.go:readRemotesAndEmail"}, "list the remotes with git.ListRemotes"},
		"ParseRemotes":        {[]string{gitPkg + "/remotes.go:ListRemotes", gitPkg + "/remotes.go:ParseRemotes", "library/core/gitmsg/workspace.go:readRemotesAndEmail"}, "list the remotes with git.ListRemotes"},
	} {
		got := places[text]
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s is at %v, want only %v: %s", text, got, c.want, c.hint)
		}
	}
}

// TestLibrary_fetchURLReaders: outside core/git, only these functions read the fetch URL of a remote with git.RemoteURL or the remotes with git.ListRemotes; a push or an upload reads git.PushURL.
func TestLibrary_fetchURLReaders(t *testing.T) {
	want := []string{
		"cli/gitsocial/clone.go:ensureWorkspaceS3Alias RemoteURL",
		"cli/gitsocial/mirror.go:findMatchingS3Remote ListRemotes",
		"cli/gitsocial/mirror.go:pickFreeRemoteName ListRemotes",
		"cli/gitsocial/mirror.go:s3PushRemotes RemoteURL",
		"cli/gitsocial/personal.go:newPersonalStatusCmd RemoteURL",
		"cli/gitsocial/personal.go:personalHasOrigin RemoteURL",
		"cli/gitsocial/remote.go:newRemoteDefaultCmd RemoteURL",
		"cli/gitsocial/review.go:printUpstreamHint RemoteURL",
		"cli/gitsocial/status.go:getRemoteURL RemoteURL",
		"library/client/credential_host.go:CredentialHost ListRemotes",
		"library/client/doctor.go:checkCredentials ListRemotes",
		"library/client/doctor.go:checkPushRemote ListRemotes",
		"library/client/push.go:AllRemotes ListRemotes",
		"library/core/site/site_workspace_config.go:SetRemoteSiteOverride RemoteURL",
		"library/extensions/memo/sessions.go:hasRemote RemoteURL",
		"library/extensions/review/items.go:CountForkPRsForOtherRepositories RemoteURL",
		"library/extensions/review/refs.go:RemoteBranchRef RemoteURL",
		"library/extensions/review/refs.go:findRemoteForURL ListRemotes",
		"library/extensions/social/fetch.go:RepositoryAddress ListRemotes",
		"library/tui/app.go:exportArtifact RemoteURL",
	}
	var got []string
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains([]string{"RemoteURL", "ListRemotes"}, sel.Sel.Name) {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "git" {
						got = append(got, f.pkg+"/"+f.name+":"+fn.Name.Name+" "+sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	slices.Sort(got)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("the readers of the fetch URL are %q, want only %q: a push or an upload reads git.PushURL", got, want)
	}
}
