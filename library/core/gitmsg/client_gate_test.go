// client_gate_test.go - The gate that holds each client to the named readers and writers of the library
package gitmsg

import (
	"fmt"
	"go/ast"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	kindRawGit       = "raw git"
	kindProgram      = "program in a variable"
	kindSQL          = "SQL"
	kindMessageParse = "message parse"
	kindJSCopy       = "JS copies"
	siteAssetsDir    = "library/core/site/assets"
)

// clientGitRunners are the functions of core/git that run the git arguments that the caller gives as text.
func clientGitRunners() []string {
	return []string{"DefaultExec", "ExecGit", "ExecGitContext", "ExecGitTransferContext"}
}

// clientCacheSQL are the functions of core/cache that give a database handle, take one, take SQL text or build it.
func clientCacheSQL() []string {
	return []string{"AfterCursor", "CanonicalBranch", "DB", "EditRowids", "EscapeLike", "EventStateMatch", "ExecLocked", "HasProposedColumn", "HashPrefixMatch", "ItemCandidates", "LiveBranch", "LiveFirstOrder", "LiveItemBranch", "QueryLocked", "ReadStateJoin", "RebuildCSVLinkingTable", "RegisterSchema", "ResolvedSelect", "ScanResolved", "StateIn", "UpsertVirtualCommit"}
}

// clientMessageParsers are the functions of core/protocol that parse the text of a commit message or of a part of it.
func clientMessageParsers() []string {
	return []string{"ExtractCleanContent", "ExtractTrailers", "HeaderLineStart", "ParseHeader", "ParseMessage", "ParseRefSection", "SplitSubjectBody", "UnquoteContent"}
}

// clientDotImportRefused are the packages that a client must not import with a dot, because the gate then cannot see their calls.
func clientDotImportRefused() []string {
	return []string{gitPkg, cachePkg, protocolPkg, "os/exec", "database/sql"}
}

// clientSkipped holds each non-test Go file of a client that is no client, with its reason.
func clientSkipped() map[string]string {
	return map[string]string{
		"library/tui/test/fixture.go": "the fixture repositories of the TUI tests, which only the tests import",
	}
}

// clientCeilings holds the count of each exception of a client file by kind, as "file kind"; a count goes down only.
func clientCeilings() map[string]int {
	return map[string]int{
		"cli/gitsocial/clone.go raw git":                                   5,
		"cli/gitsocial/credentials.go raw git":                             1,
		"cli/gitsocial/fork_create.go raw git":                             5,
		"cli/gitsocial/id.go raw git":                                      1,
		"cli/gitsocial/mirror.go raw git":                                  9,
		"cli/gitsocial/personal.go raw git":                                5,
		"cli/gitsocial/remote.go raw git":                                  2,
		"cli/gitsocial/serve.go raw git":                                   1,
		"cli/gitsocial/status.go raw git":                                  1,
		"cli/gitsocial/fork_create.go program in a variable":               1,
		"cli/gitsocial/pager.go program in a variable":                     1,
		"library/tui/tuicore/component_form_base.go program in a variable": 1,
		"cli/gitsocial/history.go SQL":                                     1,
		"cli/gitsocial/show.go SQL":                                        1,
		"library/tui/tuireview/util_register.go SQL":                       1,
		"cli/gitsocial/pm.go message parse":                                3,
		"cli/gitsocial/review.go message parse":                            1,
		"library/tui/app.go message parse":                                 1,
		"library/tui/tuicore/util_links.go message parse":                  2,
		"library/tui/tuimemo/view_memo_history.go message parse":           2,
		"library/tui/tuipm/view_issue_detail.go message parse":             2,
		"library/tui/tuisocial/util_adapters.go message parse":             1,
		"library/core/site/assets/gs-app.js JS copies":                     2,
		"library/core/site/assets/gs-core.js JS copies":                    38,
		"library/core/site/assets/gs-render.js JS copies":                  11,
		"library/core/site/assets/gs-upgrade.js JS copies":                 3,
		"library/core/site/assets/index.html JS copies":                    1,
	}
}

// jsCopyRe matches a comment that says that its line is a second copy of a rule: a copy phrase after //, /* or <!--, or on a line that starts with *.
var jsCopyRe = regexp.MustCompile(`(?i)(//|/\*|<!--|^\s*\*).*\b(mirror|mirrors|mirroring|copy of|must match|same as|in sync)\b`)

// isClientFile reports whether a package directory is of a client: the CLI or the TUI.
func isClientFile(pkg string) bool {
	return pkg == "cli" || strings.HasPrefix(pkg, "cli/") || pkg == "library/tui" || strings.HasPrefix(pkg, "library/tui/")
}

// clientGoCounts counts the raw git, the program, the SQL and the message parse calls of one Go file.
func clientGoCounts(f gateFile) map[string]int {
	counts := map[string]int{}
	isHandle := func(expr ast.Expr) bool {
		star, ok := expr.(*ast.StarExpr)
		if !ok {
			return false
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "DB" && sel.Sel.Name != "Tx") {
			return false
		}
		x, ok := sel.X.(*ast.Ident)
		return ok && f.imports[x.Name] == "database/sql"
	}
	handles := map[string]bool{}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		var names []*ast.Ident
		switch n := n.(type) {
		case *ast.Field:
			if isHandle(n.Type) {
				names = n.Names
			}
		case *ast.ValueSpec:
			if n.Type != nil && isHandle(n.Type) {
				names = n.Names
			}
		}
		for _, name := range names {
			handles[name.Name] = true
		}
		return true
	})
	ast.Inspect(f.ast, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkg, name := f.imports[x.Name], n.Sel.Name
			switch {
			case pkg == gitPkg && slices.Contains(clientGitRunners(), name):
				counts[kindRawGit]++
			case pkg == cachePkg && slices.Contains(clientCacheSQL(), name), pkg == "database/sql":
				counts[kindSQL]++
			case pkg == protocolPkg && slices.Contains(clientMessageParsers(), name):
				counts[kindMessageParse]++
			case pkg == "os" && name == "StartProcess":
				counts[kindProgram]++
			case pkg == "" && handles[x.Name]:
				counts[kindSQL]++
			}
		case *ast.CompositeLit:
			if sel, ok := n.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Cmd" {
				if x, ok := sel.X.(*ast.Ident); ok && f.imports[x.Name] == "os/exec" {
					counts[kindProgram]++
				}
			}
		case *ast.CallExpr:
			program := -1
			switch {
			case isPkgCall(f, n, "os/exec", "Command"):
				program = 0
			case isPkgCall(f, n, "os/exec", "CommandContext"):
				program = 1
			}
			if program < 0 || program >= len(n.Args) {
				return true
			}
			text, ok := stringLit(n.Args[program])
			switch {
			case !ok:
				counts[kindProgram]++
			case strings.TrimSuffix(path.Base(text), ".exe") == "git":
				counts[kindRawGit]++
			}
		}
		return true
	})
	return counts
}

// clientDotImports gives one line for each dot import of a refused package in one Go file.
func clientDotImports(f gateFile) []string {
	var out []string
	for _, spec := range f.ast.Imports {
		ipath := strings.TrimPrefix(strings.Trim(spec.Path.Value, `"`), gateModule)
		if spec.Name != nil && spec.Name.Name == "." && slices.Contains(clientDotImportRefused(), ipath) {
			out = append(out, fmt.Sprintf("%s/%s imports %s with a dot: import it by its name", f.pkg, f.name, ipath))
		}
	}
	return out
}

// clientJSCount counts the comments of a site script that say that their line is a second copy of a rule.
func clientJSCount(text string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if jsCopyRe.MatchString(line) {
			n++
		}
	}
	return n
}

// clientSkipViolations gives one line for each skipped file that is not in the files, and for each file that imports the package of a skipped file.
func clientSkipViolations(files []gateFile, skipped map[string]string) []string {
	var out []string
	for skip := range skipped {
		pkg := path.Dir(skip)
		if !slices.ContainsFunc(files, func(f gateFile) bool { return f.pkg+"/"+f.name == skip }) {
			out = append(out, "a skipped file is not in the code, remove it from clientSkipped: "+skip)
		}
		for _, f := range files {
			if f.pkg != pkg && slices.Contains(slices.Collect(maps.Values(f.imports)), pkg) {
				out = append(out, fmt.Sprintf("%s/%s imports %s, so the skipped file %s is not test support", f.pkg, f.name, pkg, skip))
			}
		}
	}
	slices.Sort(out)
	return out
}

// clientCounts gives the count of each kind of each client file, as "file kind", and one line for each dot import of a refused package.
func clientCounts(t *testing.T, root string, files []gateFile) (map[string]int, []string) {
	t.Helper()
	out := map[string]int{}
	var dots []string
	for _, f := range files {
		file := f.pkg + "/" + f.name
		if _, ok := clientSkipped()[file]; ok || !isClientFile(f.pkg) {
			continue
		}
		dots = append(dots, clientDotImports(f)...)
		for kind, n := range clientGoCounts(f) {
			out[file+" "+kind] = n
		}
	}
	assets := filepath.Join(root, siteAssetsDir)
	err := filepath.WalkDir(assets, func(file string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "grammars" || d.Name() == "fonts") {
			return filepath.SkipDir
		}
		inAssets, _ := filepath.Rel(assets, file)
		ext := filepath.Ext(file)
		if d.IsDir() || inAssets == "prism.js" || inAssets == "icons.js" || (ext != ".js" && ext != ".mjs" && ext != ".html") {
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if n := clientJSCount(string(data)); n > 0 {
			out[siteAssetsDir+"/"+filepath.ToSlash(inAssets)+" "+kindJSCopy] = n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read %s: %v", siteAssetsDir, err)
	}
	return out, dots
}

// clientCeilingViolations gives one line for each count above its ceiling, below its ceiling, or with no line in the table.
func clientCeilingViolations(found, ceilings map[string]int) []string {
	var out []string
	for key, n := range found {
		ceiling, ok := ceilings[key]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s: %d, and the file has no line in clientCeilings: call a named reader or writer of the library", key, n))
		case n > ceiling:
			out = append(out, fmt.Sprintf("%s: %d, above its ceiling %d: call a named reader or writer of the library", key, n, ceiling))
		case n < ceiling:
			out = append(out, fmt.Sprintf("%s: %d, below its ceiling %d: lower the line %q of clientCeilings to %d", key, n, ceiling, key, n))
		}
	}
	for key, ceiling := range ceilings {
		if _, ok := found[key]; !ok {
			out = append(out, fmt.Sprintf("%s: 0, below its ceiling %d: remove the line %q of clientCeilings", key, ceiling, key))
		}
	}
	slices.Sort(out)
	return out
}

// TestLibrary_clientsUseTheLibrary: each client file, the CLI, the TUI and the site scripts, has the count of clientCeilings for each kind of call that does not go through a named reader or writer of the library, no client imports a refused package with a dot, and each skipped file is test support.
func TestLibrary_clientsUseTheLibrary(t *testing.T) {
	root := moduleRoot(t)
	files := parseGateFiles(t, root, "library", "cli")
	found, dots := clientCounts(t, root, files)
	if len(found) == 0 {
		t.Fatal("no count in a client: the gate reads nothing")
	}
	for _, msg := range dots {
		t.Error(msg)
	}
	for _, msg := range clientCeilingViolations(found, clientCeilings()) {
		t.Error(msg)
	}
	for _, msg := range clientSkipViolations(files, clientSkipped()) {
		t.Error(msg)
	}
}

// TestLibrary_clientsUseTheLibrary_samples: each name and each form of the gate counts one, a named reader counts none, a file one call above or below its ceiling or with no line fails, a refused dot import fails, and a skipped file that is gone or imported fails.
func TestLibrary_clientsUseTheLibrary_samples(t *testing.T) {
	imports := map[string]string{"git": gitPkg, "cache": cachePkg, "protocol": protocolPkg, "exec": "os/exec", "sql": "database/sql", "os": "os"}
	goCounts := func(body string) map[string]int {
		f := sampleGateFile(t, "cli/sample", "package sample\nfunc sample(ctx context.Context, dir, msg, name string) {\n"+body+"\n}\n")
		f.imports = imports
		return clientGoCounts(f)
	}
	one := map[string]string{
		`exec.Command("git", "status")`:             kindRawGit,
		`exec.CommandContext(ctx, "git", "log")`:    kindRawGit,
		`exec.Command("/usr/bin/git", "status")`:    kindRawGit,
		`exec.Command(name, "status")`:              kindProgram,
		`exec.CommandContext(ctx, name)`:            kindProgram,
		`_ = &exec.Cmd{Path: "/usr/bin/git"}`:       kindProgram,
		`os.StartProcess("/usr/bin/git", nil, nil)`: kindProgram,
		`_ = sql.ErrNoRows`:                         kindSQL,
		`var tx *sql.Tx; _ = tx`:                    kindSQL,
	}
	for _, name := range []string{"DefaultExec", "ExecGit", "ExecGitContext", "ExecGitTransferContext"} {
		one["_ = git."+name] = kindRawGit
	}
	for _, name := range []string{"AfterCursor", "CanonicalBranch", "DB", "EditRowids", "EscapeLike", "EventStateMatch", "ExecLocked", "HasProposedColumn", "HashPrefixMatch", "ItemCandidates", "LiveBranch", "LiveFirstOrder", "LiveItemBranch", "QueryLocked", "ReadStateJoin", "RebuildCSVLinkingTable", "RegisterSchema", "ResolvedSelect", "ScanResolved", "StateIn", "UpsertVirtualCommit"} {
		one["_ = cache."+name] = kindSQL
	}
	for _, name := range []string{"ExtractCleanContent", "ExtractTrailers", "HeaderLineStart", "ParseHeader", "ParseMessage", "ParseRefSection", "SplitSubjectBody", "UnquoteContent"} {
		one["_ = protocol."+name+"(msg)"] = kindMessageParse
	}
	for body, kind := range one {
		if got := goCounts(body); len(got) != 1 || got[kind] != 1 {
			t.Errorf("%q counts %v, want one %s", body, got, kind)
		}
	}
	if got := goCounts(`var db *sql.DB; db.Exec("DELETE FROM x")`); got[kindSQL] != 2 {
		t.Errorf("a handle and its method count %v, want 2 SQL", got)
	}
	free := `git.RemoteURL(dir, "origin"); exec.Command("open", dir); exec.Command("sh", "-c", "git status"); cache.GetStats(dir); cache.AnyItemCandidates("", msg); protocol.ParseRef(msg); protocol.NormalizeURL(msg); protocol.ParseRepo(msg); protocol.FindRefs(msg)`
	if got := goCounts(free); len(got) != 0 {
		t.Errorf("the gate counts a named reader or another program: %v", got)
	}
	key := "cli/sample/sample.go " + kindRawGit
	at := map[string]int{key: 2}
	if v := clientCeilingViolations(map[string]int{key: 2}, at); len(v) != 0 {
		t.Errorf("the gate refuses a file at its ceiling: %v", v)
	}
	for n, want := range map[int]string{3: "above its ceiling", 1: "lower the line", 0: "remove the line"} {
		found := map[string]int{}
		if n > 0 {
			found[key] = n
		}
		if v := clientCeilingViolations(found, at); len(v) != 1 || !strings.Contains(v[0], want) {
			t.Errorf("a count of %d at a ceiling of 2 gives %v, want %q", n, v, want)
		}
	}
	if v := clientCeilingViolations(map[string]int{key: 1}, nil); len(v) != 1 || !strings.Contains(v[0], "no line in clientCeilings") {
		t.Errorf("the gate does not refuse a file with no line: %v", v)
	}
	for _, form := range []string{"  // ", "  /* ", "<!-- ", "   * "} {
		for _, phrase := range []string{"mirror", "Mirrors", "mirroring", "copy of", "must match", "same as", "in sync"} {
			if n := clientJSCount(form + "A_RE " + phrase + " validKey in site_config.go\n"); n != 1 {
				t.Errorf("the comment %q %q counts %d, want 1", form, phrase, n)
			}
		}
	}
	if n := clientJSCount("  const label = \"mirrors\";\n  // the class is mirrored onto classList\n"); n != 0 {
		t.Errorf("a string and another word count %d, want 0", n)
	}
	for _, pkg := range []string{gitPkg, cachePkg, protocolPkg, "os/exec", "database/sql"} {
		f := sampleGateFile(t, "cli/sample", "package sample\nimport . \""+gateModule+pkg+"\"\n")
		if v := clientDotImports(f); len(v) != 1 {
			t.Errorf("a dot import of %s gives %v, want one line", pkg, v)
		}
		f = sampleGateFile(t, "cli/sample", "package sample\nimport \""+gateModule+pkg+"\"\n")
		if v := clientDotImports(f); len(v) != 0 {
			t.Errorf("an import of %s by its name gives %v", pkg, v)
		}
	}
	fixture := gateFile{pkg: "library/tui/test", name: "fixture.go", imports: map[string]string{}}
	user := gateFile{pkg: "cli/gitsocial", name: "zz.go", imports: map[string]string{"test": "library/tui/test"}}
	skipped := map[string]string{"library/tui/test/fixture.go": "test support"}
	if v := clientSkipViolations([]gateFile{fixture}, skipped); len(v) != 0 {
		t.Errorf("the gate refuses a skipped file that only tests import: %v", v)
	}
	if v := clientSkipViolations(nil, skipped); len(v) != 1 || !strings.Contains(v[0], "not in the code") {
		t.Errorf("the gate does not refuse a skipped file that is gone: %v", v)
	}
	if v := clientSkipViolations([]gateFile{fixture, user}, skipped); len(v) != 1 || !strings.Contains(v[0], "not test support") {
		t.Errorf("the gate does not refuse a skipped file that a non-test file imports: %v", v)
	}
}
