// workspace_gate_test.go - The gate that holds the library to one workspace value for each command
package gitmsg

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var updateWorkspaceTodo = flag.Bool("update", false, "write the list of the workspace violations of today")

const (
	workspaceTodoFile = "testdata/workspace-todo.txt"
	gateModule        = "github.com/gitsocial-org/gitsocial/"
	gitmsgPkg         = "library/core/gitmsg"
	gitPkg            = "library/core/git"
)

// gateFile is one parsed non-test Go file with its package directory and its import names.
type gateFile struct {
	pkg, name string
	ast       *ast.File
	imports   map[string]string
}

// TestLibrary_oneWorkspacePerCommand: each package has one level, the workspace level reads the git root only from the value, each violation of the eight workspace rules is on the sorted list, and each line of the list is a violation; -update writes the list.
func TestLibrary_oneWorkspacePerCommand(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	levels := map[string]string{}
	for _, f := range files {
		if _, ok := levels[f.pkg]; ok {
			continue
		}
		matched := packageLevels(f.pkg)
		if len(matched) != 1 {
			t.Errorf("package %s is in %d levels %v of the gate, want one", f.pkg, len(matched), matched)
			continue
		}
		levels[f.pkg] = matched[0]
	}
	dirFuncs := directoryFuncs(files)
	used := map[string]bool{}
	var found []string
	for _, f := range files {
		found = append(found, fileViolations(f, levels[f.pkg], dirFuncs, used)...)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for key := range clockAllowed() {
		if !used[key] {
			t.Errorf("a clock read on the allowed list is not in the code, remove it: %s", key)
		}
	}
	for name := range otherDirNames() {
		if !used[name] {
			t.Errorf("a directory name on the allowed list is not in the code, remove it: %s", name)
		}
	}
	for key := range readAllowed() {
		if !used[key] {
			t.Errorf("a read of the value on the allowed list is not in the code, remove it: %s", key)
		}
	}
	for key := range readerAllowed() {
		if !used[key] {
			t.Errorf("a reader on the allowed list is not in the code, remove it: %s", key)
		}
	}
	for key := range emptyDirAllowed() {
		if !used[key] {
			t.Errorf("an empty directory on the allowed list is not in the code, remove it: %s", key)
		}
	}
	for key := range fieldAllowed() {
		if !used[key] {
			t.Errorf("a field on the allowed list is not in the code, remove it: %s", key)
		}
	}
	if *updateWorkspaceTodo {
		if err := os.WriteFile(workspaceTodoFile, []byte(strings.Join(found, "\n")+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", workspaceTodoFile, err)
		}
		return
	}
	data, err := os.ReadFile(workspaceTodoFile)
	if err != nil {
		t.Fatalf("read %s: %v", workspaceTodoFile, err)
	}
	listed := slices.DeleteFunc(strings.Split(string(data), "\n"), func(line string) bool { return line == "" })
	if !slices.IsSorted(listed) || len(slices.Compact(slices.Clone(listed))) != len(listed) {
		t.Errorf("%s is not sorted or has a duplicate line", workspaceTodoFile)
	}
	for _, v := range found {
		if !slices.Contains(listed, v) {
			t.Errorf("a new violation, not on %s: %s", workspaceTodoFile, v)
		}
	}
	for _, line := range listed {
		if !slices.Contains(found, line) {
			t.Errorf("a line of %s is no longer a violation, remove it: %s", workspaceTodoFile, line)
		}
	}
}

// moduleRoot returns the directory of go.mod above the package directory.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the package directory")
		}
		dir = parent
	}
}

// parseGateFiles parses each non-test Go file under the directories of root, outside testdata and each directory that the go tool skips (a name that starts with . or _).
func parseGateFiles(t *testing.T, root string, dirs ...string) []gateFile {
	t.Helper()
	var out []gateFile
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, filepath.Dir(path))
			imports := map[string]string{}
			for _, spec := range f.Imports {
				ipath, _ := strconv.Unquote(spec.Path.Value)
				name := ipath[strings.LastIndex(ipath, "/")+1:]
				if spec.Name != nil {
					name = spec.Name.Name
				}
				imports[name] = strings.TrimPrefix(ipath, gateModule)
			}
			out = append(out, gateFile{pkg: filepath.ToSlash(rel), name: filepath.Base(path), ast: f, imports: imports})
			return nil
		})
		if err != nil {
			t.Fatalf("parse %s: %v", dir, err)
		}
	}
	return out
}

// packageLevels returns each level of the gate whose list holds the package directory.
func packageLevels(pkg string) []string {
	lists := map[string][]string{
		"workspace": {"library/extensions/**", "library/core/fetch", "library/core/notifications", "library/core/notifications/**", "library/core/search", "library/core/site", "library/client", "library/import", "library/import/**", "library/proposals"},
		"directory": {gitPkg, gitmsgPkg, "library/core/cache", "library/core/objstore", "library/core/objstore/**", "library/core/storage", "library/core/protocol", "library/core/resolve", "library/core/settings", "library/core/identity", "library/core/identity/**", "library/core/log", "library/core/text", "library/core/result"},
		"entry":     {"cli/gitsocial", "library/tui", "library/tui/**"},
		"none":      {"library/internal/testutil", "cli/gitsocial-notifier"},
	}
	var out []string
	for level, patterns := range lists {
		if slices.ContainsFunc(patterns, func(pattern string) bool {
			prefix, ok := strings.CutSuffix(pattern, "**")
			return ok && strings.HasPrefix(pkg, prefix) || pkg == pattern
		}) {
			out = append(out, level)
		}
	}
	slices.Sort(out)
	return out
}

// pieceNames holds the names of the pieces of the value, in lower case, that no parameter or field of the workspace level has.
func pieceNames() []string {
	return []string{"workdir", "workspacedir", "dir", "wd", "workspaceurl", "workspacerepourl", "forkurls", "trusted", "useremail", "today", "now", "gitroot", "commondir"}
}

// otherDirNames holds each name, in lower case, of a directory that is not the workspace, with its reason.
func otherDirNames() map[string]string {
	return map[string]string{
		"storagedir":  "the bare clone of a followed repository",
		"forkdir":     "the bare clone of a registered fork",
		"repodir":     "the repository of the URL that the caller gives next to it",
		"diffdir":     "the workspace or the fork clone that holds the commits of a diff",
		"gitdir":      "the git directory that git gives the remote helper",
		"storedir":    "the avatar store of an imported repository in the cache directory",
		"treedir":     "a directory path inside the git tree of a site page",
		"sharddir":    "the bucket key prefix of a shard corpus of the site",
		"clickdir":    "the directory of the click sockets of the running TUIs",
		"clonedir":    "the common git directory of a workspace of the cache that holds the rows of a followed repository",
		"personaldir": "the personal bare repository of the user",
	}
}

// fieldAllowed holds each struct field of the workspace level whose name is a piece name but whose value is not the workspace, with its reason.
func fieldAllowed() map[string]string {
	return map[string]string{
		"library/core/site.ForkPull.Dir":              "the bare clone that holds the head of a fork pull request",
		"library/core/site.sitePageList.Dir":          "the directory of a list page on the site",
		"library/extensions/social.Display.UserEmail": "a key of the --json output of a post, empty in the CLI; the TUI sets it from the value of its load",
		"library/extensions/social.Display.Workdir":   "a key of the --json output of a post, no longer written",
	}
}

// readAllowed holds each function of the workspace level that reads the value one time, with its reason.
func readAllowed() map[string]string {
	return map[string]string{
		"library/core/fetch.WorkspaceClone": "the clone of an identity in the cache, checked against the identity before a fetch",
		"library/import.Run":                "the value at the end of a long import, for the fetch or the sync after it",
	}
}

// readerAllowed holds each call of a reader of rule 1 that reads what the value does not hold, with its reason.
func readerAllowed() map[string]string {
	return map[string]string{
		"library/extensions/review.findRemoteForURL git.ListRemotes":  "the name of the git remote of a URL that is not the origin",
		"library/extensions/social.RepositoryAddress git.ListRemotes": "the URL of the git remote of an identity that is not the origin or a fork",
		"library/client.AllRemotes git.ListRemotes":                   "the name of each git remote, the targets of a push to all",
		"library/client.CredentialHost git.ListRemotes":               "the URLs of the remote that a user names",
		"library/client.checkCredentials git.ListRemotes":             "each remote with an s3 push URL, whose host needs a key pair",
		"library/client.checkPushRemote git.ListRemotes":              "whether the repository has a remote",
		"cli/gitsocial.findMatchingS3Remote git.ListRemotes":          "the git remote of an s3 identity that the mirror gives",
		"cli/gitsocial.pickFreeRemoteName git.ListRemotes":            "the names of the git remotes, so that a new remote gets a free name",
	}
}

// emptyDirAllowed holds each callee of the directory level that the workspace level can give "" as a directory, with its reason.
func emptyDirAllowed() map[string]string {
	return map[string]string{
		"library/core/objstore.NewLocalCommitSource": "the source binds to the git directory of its first parameter",
	}
}

// directoryParamNames holds the parameter names, in lower case, that mark a function of the directory level as one that takes a directory.
func directoryParamNames() []string {
	return []string{"workdir", "dir", "repopath", "repodir", "gitdir", "storagedir", "forkdir"}
}

// clockAllowed holds each clock read of the workspace level that is a duration, a timeout or a log line, with its reason.
func clockAllowed() map[string]string {
	return map[string]string{
		"library/core/fetch.FetchAll time.Now":                   "a duration for a log line",
		"library/core/site.siteItemChips time.Now":               "the overdue mark of a static page at its build, which the remote helper runs with no command value",
		"library/core/fetch.FetchAll time.Since":                 "a duration for a log line",
		"library/core/search.Search time.Now":                    "the execution time of the search",
		"library/core/search.Search time.Since":                  "the execution time of the search",
		"library/core/notifications/click.Send time.Now":         "the deadline of a socket write",
		"library/core/notifications/click.readLine time.Now":     "the deadline of a socket read",
		"library/core/notifications/desktop.dbusNotify time.Now": "the deadline of the wait for a click",
		"library/core/notifications/desktop.busAuth time.Now":    "the deadline of a bus read",
		"library/core/notifications/desktop.busWrite time.Now":   "the deadline of a bus write",
		"library/core/notifications/desktop.busReply time.Now":   "the deadline of a bus read",
	}
}

// directoryFuncs maps each package of the directory level that takes a directory to its functions and the index of each directory parameter.
func directoryFuncs(files []gateFile) map[string]map[string][]int {
	out := map[string]map[string][]int{}
	for _, f := range files {
		if !slices.Contains([]string{gitPkg, gitmsgPkg, "library/core/objstore", "library/core/storage"}, f.pkg) {
			continue
		}
		for _, decl := range f.ast.Decls {
			d, ok := decl.(*ast.FuncDecl)
			if !ok || d.Recv != nil || !d.Name.IsExported() {
				continue
			}
			var indexes []int
			i := 0
			for _, field := range d.Type.Params.List {
				for _, name := range field.Names {
					if slices.Contains(directoryParamNames(), strings.ToLower(name.Name)) {
						indexes = append(indexes, i)
					}
					i++
				}
			}
			if len(indexes) > 0 {
				if out[f.pkg] == nil {
					out[f.pkg] = map[string][]int{}
				}
				out[f.pkg][d.Name.Name] = indexes
			}
		}
	}
	return out
}

// fileViolations returns one line for each violation of the workspace rules in one parsed file, and marks each allowed entry that it uses.
func fileViolations(f gateFile, level string, dirFuncs map[string]map[string][]int, used map[string]bool) []string {
	var out []string
	add := func(rule, owner, detail string) {
		out = append(out, rule+" "+f.pkg+"."+owner+" "+detail)
	}
	for _, spec := range f.ast.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		path = strings.TrimPrefix(path, gateModule)
		if spec.Name != nil && spec.Name.Name == "." && slices.Contains([]string{"time", gitPkg, gitmsgPkg}, path) {
			add("7", f.name, "import . "+path)
		}
	}
	readers := map[string][]string{gitmsgPkg: {"ResolveRepoURL", "GetForks", "ForkAddresses"}, gitPkg: {"GetOriginURL", "ReadOriginURL", "GetUserEmail", "ListRemotes"}}
	reader := func(owner, detail string) {
		key := f.pkg + "." + owner + " " + detail
		if _, ok := readerAllowed()[key]; ok {
			used[key] = true
			return
		}
		add("1", owner, detail)
	}
	checkNames := func(owner string, fields *ast.FieldList, isStruct bool) {
		if level != "workspace" || fields == nil {
			return
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				lower := strings.ToLower(name.Name)
				if key := f.pkg + "." + owner + "." + name.Name; isStruct {
					if _, ok := fieldAllowed()[key]; ok {
						used[key] = true
						continue
					}
				}
				if slices.Contains(pieceNames(), lower) {
					add("3", owner, name.Name)
				}
				if _, ok := otherDirNames()[lower]; ok {
					used[lower] = true
				}
			}
		}
	}
	calls := map[string]int{}
	literals := map[string]int{}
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
			case *ast.FuncType:
				checkNames(owner, n.Params, false)
			case *ast.StructType:
				checkNames(owner, n.Fields, true)
			case *ast.CompositeLit:
				if sel, ok := n.Type.(*ast.SelectorExpr); ok && f.pkg != gitmsgPkg && sel.Sel.Name == "Workspace" {
					if x, ok := sel.X.(*ast.Ident); ok && f.imports[x.Name] == gitmsgPkg {
						literals[owner]++
					}
				}
			case *ast.CallExpr:
				if detail := pieceReaderCall(n, f.imports); detail != "" && f.pkg != gitmsgPkg && f.pkg != gitPkg {
					reader(owner, detail)
				}
				if level == "workspace" {
					for _, key := range directoryArgViolations(n, f.imports, dirFuncs, used) {
						calls[owner+" "+key]++
					}
				}
			case *ast.SelectorExpr:
				x, ok := n.X.(*ast.Ident)
				if !ok {
					return true
				}
				path := f.imports[x.Name]
				if slices.Contains(readers[path], n.Sel.Name) && f.pkg != gitmsgPkg && f.pkg != gitPkg || path == gitPkg && n.Sel.Name == "GetRootDir" && level == "workspace" {
					reader(owner, x.Name+"."+n.Sel.Name)
				}
				if path == gitmsgPkg && n.Sel.Name == "Workspace" && level == "directory" {
					add("4", owner, "gitmsg.Workspace")
				}
				if path == "time" && level == "workspace" && slices.Contains([]string{"Now", "Since", "Until"}, n.Sel.Name) {
					key := f.pkg + "." + owner + " time." + n.Sel.Name
					if _, ok := clockAllowed()[key]; ok {
						used[key] = true
					} else {
						add("6", owner, "time."+n.Sel.Name)
					}
				}
			}
			return true
		})
	}
	for _, decl := range f.ast.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			owner := funcName(d, f.name)
			walk(owner, d)
			out = append(out, readWorkspaceViolations(f, level, owner, d, used)...)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					walk(s.Name.Name, s.Type)
				case *ast.ValueSpec:
					walk(s.Names[0].Name, s)
					out = append(out, readWorkspaceViolations(f, level, s.Names[0].Name, s, used)...)
				}
			}
		}
	}
	for key, n := range calls {
		owner, detail, _ := strings.Cut(key, " ")
		if n > 1 {
			detail += fmt.Sprintf(" x%d", n)
		}
		add("5", owner, detail)
	}
	for owner, n := range literals {
		detail := "gitmsg.Workspace{}"
		if n > 1 {
			detail += fmt.Sprintf(" x%d", n)
		}
		add("8", owner, detail)
	}
	return out
}

// pieceReaderCall returns the callee of a call that reads the user email or the forks of a directory by its literal key, else "".
func pieceReaderCall(call *ast.CallExpr, imports map[string]string) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) < 2 {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	lit, ok := call.Args[1].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	value, _ := strconv.Unquote(lit.Value)
	callee := imports[x.Name] + "." + sel.Sel.Name
	if callee == gitPkg+".GetGitConfig" && value == "user.email" || callee == gitmsgPkg+".ReadStateTips" && strings.HasPrefix(value, "refs/gitmsg/core/forks") {
		return x.Name + "." + sel.Sel.Name + " " + lit.Value
	}
	return ""
}

// directoryArgViolations returns "callee arg" for each directory argument of a call into the directory level that is not a Dir field, an allowed empty string or an allowed name.
func directoryArgViolations(call *ast.CallExpr, imports map[string]string, dirFuncs map[string]map[string][]int, used map[string]bool) []string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil
	}
	indexes := dirFuncs[imports[x.Name]][sel.Sel.Name]
	var out []string
	for _, i := range indexes {
		if i >= len(call.Args) {
			continue
		}
		arg := call.Args[i]
		var last string
		switch a := arg.(type) {
		case *ast.BasicLit:
			key := imports[x.Name] + "." + sel.Sel.Name
			if _, ok := emptyDirAllowed()[key]; ok && a.Value == `""` {
				used[key] = true
				continue
			}
		case *ast.Ident:
			last = a.Name
		case *ast.SelectorExpr:
			if a.Sel.Name == "Dir" {
				continue
			}
			last = a.Sel.Name
		}
		if _, ok := otherDirNames()[strings.ToLower(last)]; ok {
			used[strings.ToLower(last)] = true
			continue
		}
		out = append(out, x.Name+"."+sel.Sel.Name+" "+types.ExprString(arg))
	}
	return out
}

// readWorkspaceViolations checks rule 2 for one declaration: each function in it, a function literal included, has at most one gitmsg.ReadWorkspace, and only where the rule permits it.
func readWorkspaceViolations(f gateFile, level, owner string, decl ast.Node, used map[string]bool) []string {
	returnsValue := false
	if d, ok := decl.(*ast.FuncDecl); ok && f.pkg == gitmsgPkg && d.Type.Results != nil {
		returnsValue = slices.ContainsFunc(d.Type.Results.List, func(field *ast.Field) bool {
			id, ok := field.Type.(*ast.Ident)
			return ok && id.Name == "Workspace"
		})
	}
	isRead := func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.SelectorExpr:
			x, ok := e.X.(*ast.Ident)
			return ok && f.imports[x.Name] == gitmsgPkg && e.Sel.Name == "ReadWorkspace"
		case *ast.Ident:
			return f.pkg == gitmsgPkg && e.Name == "ReadWorkspace"
		}
		return false
	}
	var bodies []ast.Node
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Body != nil {
			bodies = append(bodies, d.Body)
		}
	case *ast.ValueSpec:
		bodies = append(bodies, d)
	}
	ast.Inspect(decl, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			bodies = append(bodies, lit.Body)
		}
		return true
	})
	var out []string
	for _, body := range bodies {
		count := 0
		ast.Inspect(body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if isRead(n) {
				count++
				return false
			}
			return true
		})
		key := f.pkg + "." + owner
		if _, ok := readAllowed()[key]; ok && count == 1 {
			used[key] = true
		} else if count > 0 && level != "entry" && !returnsValue {
			out = append(out, "2 "+key+" gitmsg.ReadWorkspace")
		}
		if count > 1 {
			out = append(out, fmt.Sprintf("2 %s.%s gitmsg.ReadWorkspace x%d in one function", f.pkg, owner, count))
		}
	}
	return out
}

// funcName names a function declaration as Name or Type.Name, and an init function with its file.
func funcName(d *ast.FuncDecl, file string) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		if d.Name.Name == "init" {
			return "init@" + file
		}
		return d.Name.Name
	}
	recv := d.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	if index, ok := recv.(*ast.IndexExpr); ok {
		recv = index.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name + "." + d.Name.Name
	}
	return d.Name.Name
}
