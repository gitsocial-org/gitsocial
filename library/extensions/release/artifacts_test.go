// artifacts_test.go - Tests for the artifact ref of a release under the version of resolve.VersionOf
package release

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestArtifacts_oneRefForEachForm: record, list, export and the SBOM readers use the ref of the version for v1.0.0 and 1.0.0, and a text with no release is read by the same rule.
func TestArtifacts_oneRefForEachForm(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	if res := CreateRelease(ws, "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0", SBOM: "sbom.spdx.json"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	sbom := writeArtifactFile(t, t.TempDir(), "sbom.spdx.json", spdxSBOM)
	rec := AddArtifacts(ws, "v1.0.0", []string{sbom})
	if !rec.Success || rec.Data.Version != "1.0.0" {
		t.Fatalf("AddArtifacts(v1.0.0) = %+v, want the version 1.0.0", rec)
	}
	if !refExists(workdir, "refs/gitmsg/release/1.0.0/artifacts") || refExists(workdir, "refs/gitmsg/release/v1.0.0/artifacts") {
		t.Errorf("AddArtifacts(v1.0.0) wrote no ref of the version 1.0.0, or a ref of v1.0.0")
	}
	for _, text := range []string{"1.0.0", "v1.0.0"} {
		if list := ListArtifacts(ws, text); !list.Success || len(list.Data) != 1 || list.Data[0].Filename != "sbom.spdx.json" {
			t.Errorf("ListArtifacts(%s) = %+v, want the recorded file", text, list)
		}
		dest := filepath.Join(t.TempDir(), "sbom.spdx.json")
		if exp := ExportArtifact(workdir, ws.RepoURL, "", text, "sbom.spdx.json", dest); !exp.Success {
			t.Errorf("ExportArtifact(%s) = %+v, want the file", text, exp)
		}
	}
	if raw := GetSBOMRaw(ws, "1.0.0", "", "sbom.spdx.json", ""); !raw.Success {
		t.Errorf("GetSBOMRaw(1.0.0) = %+v, want the SBOM", raw)
	}
	if summary, err := GetSBOMSummary(ws, ws.RepoURL, "1.0.0", "", "sbom.spdx.json", ""); err != nil || summary.Packages == 0 {
		t.Errorf("GetSBOMSummary(1.0.0) = %+v, %v, want the SBOM", summary, err)
	}
	if rec := AddArtifacts(ws, "v9.0.0", []string{sbom}); !rec.Success || !refExists(workdir, "refs/gitmsg/release/9.0.0/artifacts") {
		t.Errorf("AddArtifacts(v9.0.0) with no release = %+v, want the ref of 9.0.0", rec)
	}
}

// TestArtifacts_oldRefForm: a ref that older code wrote under v and the version is read; a second record writes the ref of the version, the older ref stays, and each reader gives the new content.
func TestArtifacts_oldRefForm(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	if res := CreateRelease(ws, "v1.0.0", "", CreateReleaseOptions{Tag: "v1.0.0", Version: "1.0.0"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	const old = "refs/gitmsg/release/v1.0.0/artifacts"
	if _, err := git.CommitFiles(workdir, old, "Add artifacts for v1.0.0", map[string][]byte{"sbom.spdx.json": []byte(spdxSBOM)}); err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if list := ListArtifacts(ws, "1.0.0"); !list.Success || len(list.Data) != 1 {
		t.Errorf("ListArtifacts(1.0.0) over the older ref = %+v, want its file", list)
	}
	if raw := GetSBOMRaw(ws, "1.0.0", "v1.0.0", "sbom.spdx.json", ""); !raw.Success {
		t.Errorf("GetSBOMRaw(1.0.0) over the older ref = %+v, want the SBOM", raw)
	}
	dest := filepath.Join(t.TempDir(), "sbom.spdx.json")
	if exp := ExportArtifact(workdir, ws.RepoURL, "", "1.0.0", "sbom.spdx.json", dest); !exp.Success {
		t.Errorf("ExportArtifact(1.0.0) over the older ref = %+v, want the file", exp)
	}
	const newSBOM = `{"spdxVersion": "SPDX-2.3", "packages": [{"name": "libnew"}]}`
	dir := t.TempDir()
	paths := []string{writeArtifactFile(t, dir, "app.tar.gz", "binary"), writeArtifactFile(t, dir, "sbom.spdx.json", newSBOM)}
	if rec := AddArtifacts(ws, "v1.0.0", paths); !rec.Success {
		t.Fatalf("AddArtifacts: %s", rec.Error.Message)
	}
	if !refExists(workdir, "refs/gitmsg/release/1.0.0/artifacts") || !refExists(workdir, old) {
		t.Errorf("a second record removed the older ref or wrote no ref of the version")
	}
	if list := ListArtifacts(ws, "v1.0.0"); !list.Success || len(list.Data) != 2 {
		t.Errorf("ListArtifacts(v1.0.0) after the second record = %+v, want its two files", list)
	}
	if raw := GetSBOMRaw(ws, "1.0.0", "v1.0.0", "sbom.spdx.json", ""); !raw.Success || raw.Data != newSBOM {
		t.Errorf("GetSBOMRaw(1.0.0) after the second record = %+v, want the new SBOM", raw)
	}
	app := filepath.Join(t.TempDir(), "app.tar.gz")
	if exp := ExportArtifact(workdir, ws.RepoURL, "", "1.0.0", "app.tar.gz", app); !exp.Success {
		t.Errorf("ExportArtifact(1.0.0) after the second record = %+v, want the new file", exp)
	}
}

// TestArtifacts_refOfTheTag: a ref that older code wrote under the tag of a release whose tag is not its version is read by the tag and by the version, with list, export and sbom.
func TestArtifacts_refOfTheTag(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	for _, rel := range []struct{ tag, version string }{{"release-2024", "1.2.3"}, {"v2", "2.0.0"}} {
		if res := CreateRelease(ws, rel.tag, "", CreateReleaseOptions{Tag: rel.tag, Version: rel.version, SBOM: "sbom.spdx.json"}); !res.Success {
			t.Fatalf("CreateRelease(%s): %s", rel.tag, res.Error.Message)
		}
		if _, err := git.CommitFiles(workdir, "refs/gitmsg/release/"+rel.tag+"/artifacts", "Add artifacts for "+rel.tag, map[string][]byte{"sbom.spdx.json": []byte(spdxSBOM)}); err != nil {
			t.Fatalf("CommitFiles: %v", err)
		}
		for _, text := range []string{rel.tag, rel.version, "v" + rel.version} {
			if list := ListArtifacts(ws, text); !list.Success || len(list.Data) != 1 {
				t.Errorf("ListArtifacts(%s) = %+v, want the file under the tag %s", text, list, rel.tag)
			}
			if exp := ExportArtifact(workdir, ws.RepoURL, "", text, "sbom.spdx.json", filepath.Join(t.TempDir(), "sbom.spdx.json")); !exp.Success {
				t.Errorf("ExportArtifact(%s) = %+v, want the file under the tag %s", text, exp, rel.tag)
			}
		}
		if raw := GetSBOMRaw(ws, rel.version, rel.tag, "sbom.spdx.json", ""); !raw.Success {
			t.Errorf("GetSBOMRaw(%s) = %+v, want the SBOM under the tag %s", rel.version, raw, rel.tag)
		}
		if summary, err := GetSBOMSummary(ws, ws.RepoURL, rel.version, rel.tag, "sbom.spdx.json", ""); err != nil || summary.Packages == 0 {
			t.Errorf("GetSBOMSummary(%s) = %+v, %v, want the SBOM under the tag %s", rel.version, summary, err, rel.tag)
		}
	}
}

// TestArtifacts_noLookOfAnotherRelease: a text that starts with no digit looks under no v form, so ault does not read or change the ref of the release with the tag vault.
func TestArtifacts_noLookOfAnotherRelease(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	if res := CreateRelease(ws, "vault", "", CreateReleaseOptions{Tag: "vault"}); !res.Success {
		t.Fatalf("CreateRelease: %s", res.Error.Message)
	}
	const vault = "refs/gitmsg/release/vault/artifacts"
	tip, err := git.CommitFiles(workdir, vault, "Add artifacts for vault", map[string][]byte{"vault.tar.gz": []byte("vault")})
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if list := ListArtifacts(ws, "ault"); list.Success {
		t.Errorf("ListArtifacts(ault) = %+v, want no artifacts: the files of vault are of another release", list.Data)
	}
	if exp := ExportArtifact(workdir, ws.RepoURL, "", "ault", "vault.tar.gz", filepath.Join(t.TempDir(), "vault.tar.gz")); exp.Success {
		t.Errorf("ExportArtifact(ault) = %+v, want NOT_FOUND", exp)
	}
	if rec := AddArtifacts(ws, "ault", []string{writeArtifactFile(t, t.TempDir(), "app.tar.gz", "binary")}); !rec.Success {
		t.Fatalf("AddArtifacts(ault): %s", rec.Error.Message)
	}
	if got, err := git.ReadRef(workdir, vault); err != nil || got != tip {
		t.Errorf("the ref of vault after a record of ault = %q, %v, want %q", got, err, tip)
	}
	if list := ListArtifacts(ws, "vault"); !list.Success || len(list.Data) != 1 || list.Data[0].Filename != "vault.tar.gz" {
		t.Errorf("ListArtifacts(vault) = %+v, want its own file", list)
	}
}

// TestExportArtifacts_nameOutsideTheDirectory: an export, a single export and the SBOM readers of a record that an older writer stored with ../x write no file and read no URL, and give an error that names the name.
func TestExportArtifacts_nameOutsideTheDirectory(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(spdxSBOM))
	}))
	defer srv.Close()
	branch := ReleaseBranch
	message := "Old release\n\nGitMsg: ext=\"release\"; type=\"release\"; artifact-url=\"" + srv.URL + "/dl\"; artifacts=\"../x\"; sbom=\"../s.spdx.json\"; tag=\"v3.0.0\"; version=\"3.0.0\"; v=\"0.1.0\""
	hash, err := git.CreateCommitOnBranch(workdir, git.BranchCommit{Branch: branch, Message: message, Signing: git.Unsigned})
	if err != nil {
		t.Fatal(err)
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}, git.Unsigned); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	destDir := filepath.Join(parent, "downloads")
	if err := os.Mkdir(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var results []Result[string]
	ExportArtifacts(ws, "v3.0.0", nil, destDir, func(_ string, res Result[string]) { results = append(results, res) })
	single := ExportArtifact(workdir, ws.RepoURL, ws.Address, "v3.0.0", "../x", filepath.Join(destDir, "../x"))
	results = append(results, single)
	for _, res := range results {
		if res.Success || !strings.Contains(res.Error.Message, `"../x"`) {
			t.Errorf("export of ../x = %+v, want an error that names the name", res)
		}
	}
	if len(results) != 2 {
		t.Errorf("export results = %d, want 2", len(results))
	}
	if _, err := os.Stat(filepath.Join(parent, "x")); err == nil {
		t.Error("the export wrote a file outside the directory")
	}
	if _, err := GetSBOMSummary(ws, ws.RepoURL, "3.0.0", "v3.0.0", "../s.spdx.json", srv.URL+"/dl"); err == nil || !strings.Contains(err.Error(), `"../s.spdx.json"`) {
		t.Errorf("GetSBOMSummary(../s.spdx.json) error = %v, want one that names the name", err)
	}
	if res := GetSBOMRaw(ws, "3.0.0", "v3.0.0", "../s.spdx.json", srv.URL+"/dl"); res.Success || !strings.Contains(res.Error.Message, `"../s.spdx.json"`) {
		t.Errorf("GetSBOMRaw(../s.spdx.json) = %+v, want an error that names the name", res)
	}
	for _, name := range []string{"a%2Fb", "a?b", "a#b", "a\tb", " a"} {
		if res := ExportArtifact(workdir, ws.RepoURL, ws.Address, "v3.0.0", name, filepath.Join(destDir, "x")); res.Success || !strings.Contains(res.Error.Message, fmt.Sprintf("%q", name)) {
			t.Errorf("ExportArtifact(%q) = %+v, want an error that names the name", name, res)
		}
		if _, err := GetSBOMSummary(ws, ws.RepoURL, "3.0.0", "v3.0.0", name, srv.URL+"/dl"); err == nil {
			t.Errorf("GetSBOMSummary(%q) error = nil, want one", name)
		}
		if res := GetSBOMRaw(ws, "3.0.0", "v3.0.0", name, srv.URL+"/dl"); res.Success {
			t.Errorf("GetSBOMRaw(%q) = %+v, want an error", name, res)
		}
	}
	if requests != 0 {
		t.Errorf("the readers made %d requests, want none", requests)
	}
}

// TestArtifacts_recordReplacesTheSet: a second record of one version makes a tip with only the files of that call, and SHA256SUMS names only those files.
func TestArtifacts_recordReplacesTheSet(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	ws := gitmsg.ReadWorkspace(workdir)
	dir := t.TempDir()
	if rec := AddArtifacts(ws, "1.0.0", []string{writeArtifactFile(t, dir, "app-linux.tar.gz", "linux"), writeArtifactFile(t, dir, "app-macos.tar.gz", "macos")}); !rec.Success {
		t.Fatalf("first AddArtifacts: %s", rec.Error.Message)
	}
	if rec := AddArtifacts(ws, "1.0.0", []string{writeArtifactFile(t, dir, "app-windows.zip", "windows")}); !rec.Success {
		t.Fatalf("second AddArtifacts: %s", rec.Error.Message)
	}
	const ref = "refs/gitmsg/release/1.0.0/artifacts"
	tree, err := git.ExecGit(workdir, []string{"ls-tree", "--name-only", ref})
	if err != nil {
		t.Fatalf("ls-tree: %v", err)
	}
	if got := strings.Fields(tree.Stdout); fmt.Sprint(got) != "[SHA256SUMS app-windows.zip]" {
		t.Errorf("files of the tip = %v, want [SHA256SUMS app-windows.zip]", got)
	}
	sums, err := git.ExecGit(workdir, []string{"show", ref + ":SHA256SUMS"})
	if err != nil {
		t.Fatalf("show SHA256SUMS: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(sums.Stdout), "\n"); len(lines) != 1 || !strings.HasSuffix(lines[0], "  app-windows.zip") {
		t.Errorf("SHA256SUMS = %q, want one line for app-windows.zip", sums.Stdout)
	}
}
