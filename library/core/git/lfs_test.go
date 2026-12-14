// lfs_test.go - Tests for Git LFS pointers, the object store and the batch API
package git

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestFormatLFSPointer pins the exact bytes written, which are the three lines
// the LFS v1 pointer format requires, each newline-terminated.
func TestFormatLFSPointer(t *testing.T) {
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	got := string(FormatLFSPointer(oid, 12345))
	want := "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize 12345\n"
	if got != want {
		t.Errorf("FormatLFSPointer() =\n%q\nwant\n%q", got, want)
	}
	if !IsLFSPointer([]byte(got)) {
		t.Error("IsLFSPointer() = false for freshly formatted pointer")
	}
}

// TestLFSPointerRoundTrip checks that formatting then parsing returns the same
// oid and size, across the sizes a real artifact takes.
func TestLFSPointerRoundTrip(t *testing.T) {
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	for _, size := range []int64{1, 42, 1024, 1 << 30, 1<<62 - 1} {
		gotOID, gotSize, ok := ParseLFSPointer(FormatLFSPointer(oid, size))
		if !ok {
			t.Errorf("size %d: ParseLFSPointer() ok = false", size)
			continue
		}
		if gotOID != oid {
			t.Errorf("size %d: oid = %q, want %q", size, gotOID, oid)
		}
		if gotSize != size {
			t.Errorf("size %d: size = %d", size, gotSize)
		}
	}
}

// TestParseLFSPointerRejects covers the inputs that must not be read as a
// pointer, so unrelated file content is never mistaken for one.
func TestParseLFSPointerRejects(t *testing.T) {
	const oidLine = "oid sha256:4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393\n"
	tests := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"plain text", "just a regular file\n"},
		{"version line missing", oidLine + "size 10\n"},
		{"version line not first", "\n" + lfsPointerPrefix + oidLine + "size 10\n"},
		{"different spec version", "version https://git-lfs.github.com/spec/v2\n" + oidLine + "size 10\n"},
		{"version line without newline", strings.TrimSuffix(lfsPointerPrefix, "\n")},
		{"no oid", lfsPointerPrefix + "size 10\n"},
		{"empty oid", lfsPointerPrefix + "oid sha256:\nsize 10\n"},
		{"no size", lfsPointerPrefix + oidLine},
		{"non-numeric size", lfsPointerPrefix + oidLine + "size abc\n"},
		{"negative size", lfsPointerPrefix + oidLine + "size -5\n"},
		{"unsupported hash algorithm", lfsPointerPrefix + "oid sha1:abc123\nsize 10\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oid, size, ok := ParseLFSPointer([]byte(tt.data))
			if ok {
				t.Errorf("ParseLFSPointer() ok = true (oid %q, size %d), want false", oid, size)
			}
		})
	}
}

// TestParseLFSPointerTolerates covers well-formed pointers that carry more than
// the two fields we read, which the LFS spec permits.
func TestParseLFSPointerTolerates(t *testing.T) {
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	tests := []struct {
		name string
		data string
	}{
		{"extra key", lfsPointerPrefix + "ext-0-shalink sha256:deadbeef\noid sha256:" + oid + "\nsize 7\n"},
		{"no trailing newline", lfsPointerPrefix + "oid sha256:" + oid + "\nsize 7"},
		{"trailing blank lines", lfsPointerPrefix + "oid sha256:" + oid + "\nsize 7\n\n\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotOID, gotSize, ok := ParseLFSPointer([]byte(tt.data))
			if !ok || gotOID != oid || gotSize != 7 {
				t.Errorf("ParseLFSPointer() = %q, %d, %v; want %q, 7, true", gotOID, gotSize, ok, oid)
			}
		})
	}
}

// TestParseLFSPointerZeroSize documents that an empty file does not round-trip:
// FormatLFSPointer writes a valid `size 0` pointer, but ParseLFSPointer treats
// any non-positive size as "not a pointer", so callers fall back to raw content.
func TestParseLFSPointerZeroSize(t *testing.T) {
	const oid = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	data := FormatLFSPointer(oid, 0)
	if !IsLFSPointer(data) {
		t.Fatal("IsLFSPointer() = false for a size-0 pointer")
	}
	if _, _, ok := ParseLFSPointer(data); ok {
		t.Error("ParseLFSPointer() now accepts size 0; update this test and the callers that rely on the fallback")
	}
}

// TestIsLFSPointer checks the prefix test on its own, since it gates every read
// path that decides whether a file is content or a pointer.
func TestIsLFSPointer(t *testing.T) {
	tests := []struct {
		name string
		data string
		want bool
	}{
		{"valid prefix", lfsPointerPrefix + "oid sha256:abc\nsize 1\n", true},
		{"prefix only", lfsPointerPrefix, true},
		{"empty", "", false},
		{"prefix without newline", strings.TrimSuffix(lfsPointerPrefix, "\n"), false},
		{"prefix later in the file", "# notes\n" + lfsPointerPrefix, false},
		{"leading whitespace", " " + lfsPointerPrefix, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsLFSPointer([]byte(tt.data)); got != tt.want {
				t.Errorf("IsLFSPointer() = %v, want %v", got, tt.want)
			}
		})
	}
}

// FuzzParseLFSPointer checks the pointer parser against FormatLFSPointer.
func FuzzParseLFSPointer(f *testing.F) {
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	seeds := []string{
		lfsPointerPrefix + "oid sha256:" + oid + "\nsize 12345\n",
		lfsPointerPrefix + "oid sha256:" + oid + "\nsize 0\n",
		lfsPointerPrefix + "size 12345\noid sha256:" + oid + "\n",
		lfsPointerPrefix + "oid sha256:" + oid + "\nsize 99999999999999999999\n",
		lfsPointerPrefix + "ext-0-shalink sha256:deadbeef\noid sha256:" + oid + "\nsize 7\n",
		lfsPointerPrefix + "oid sha1:abc123\nsize 10\n",
		lfsPointerPrefix,
		"version https://git-lfs.github.com/spec/v2\noid sha256:" + oid + "\nsize 10\n",
		"a regular file\n",
		"",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		gotOID, gotSize, ok := ParseLFSPointer(data)
		// Content without the LFS v1 version line reads as no pointer at all.
		if !IsLFSPointer(data) {
			if ok || gotOID != "" || gotSize != 0 {
				t.Fatalf("ParseLFSPointer() = %q, %d, %v for content that is not a pointer", gotOID, gotSize, ok)
			}
			return
		}
		if !ok {
			return
		}
		// An accepted pointer carries a non-empty oid and a positive size.
		if gotOID == "" || gotSize <= 0 {
			t.Fatalf("ParseLFSPointer() accepted oid %q and size %d", gotOID, gotSize)
		}
		// A re-formatted pointer parses back to the same oid and size.
		againOID, againSize, againOK := ParseLFSPointer(FormatLFSPointer(gotOID, gotSize))
		if !againOK || againOID != gotOID || againSize != gotSize {
			t.Errorf("round trip = %q, %d, %v; want %q, %d, true", againOID, againSize, againOK, gotOID, gotSize)
		}
	})
}

// TestStoreAndReadLFSObject checks that a stored object reads back byte for byte.
func TestStoreAndReadLFSObject(t *testing.T) {
	dir := initTestRepo(t)
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	payload := []byte("binary artifact content")

	if err := StoreLFSObject(dir, oid, payload); err != nil {
		t.Fatalf("StoreLFSObject() error = %v", err)
	}
	got, err := ReadLFSObject(dir, oid)
	if err != nil {
		t.Fatalf("ReadLFSObject() error = %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("ReadLFSObject() = %q, want %q", got, payload)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "lfs", "objects", oid[:2], oid[2:4], oid)); err != nil {
		t.Errorf("object is not at the sharded path: %v", err)
	}
}

// TestStoreLFSObject_keepsTheFirstWrite checks that a second store of the same oid succeeds.
func TestStoreLFSObject_keepsTheFirstWrite(t *testing.T) {
	dir := initTestRepo(t)
	const oid = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	if err := StoreLFSObject(dir, oid, []byte("first")); err != nil {
		t.Fatalf("first StoreLFSObject() error = %v", err)
	}
	if err := StoreLFSObject(dir, oid, []byte("second")); err != nil {
		t.Fatalf("second StoreLFSObject() error = %v", err)
	}
	got, err := ReadLFSObject(dir, oid)
	if err != nil {
		t.Fatalf("ReadLFSObject() error = %v", err)
	}
	if string(got) != "first" {
		t.Errorf("ReadLFSObject() = %q, want the content of the first write", got)
	}
}

// TestReadLFSObject_missing checks that an absent object reports an error.
func TestReadLFSObject_missing(t *testing.T) {
	dir := initTestRepo(t)
	if _, err := ReadLFSObject(dir, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Error("ReadLFSObject() error = nil for an object that was never stored")
	}
}

// TestStoreLFSObject_outsideRepository checks that a directory with no git dir reports an error.
func TestStoreLFSObject_outsideRepository(t *testing.T) {
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"
	if err := StoreLFSObject(t.TempDir(), oid, []byte("x")); err == nil {
		t.Error("StoreLFSObject() error = nil outside a repository")
	}
}

// linkedWorktree adds a linked worktree to a repository and returns its directory.
func linkedWorktree(t *testing.T, dir string) string {
	t.Helper()
	linked := filepath.Join(t.TempDir(), "linked")
	if _, err := ExecGit(dir, []string{"worktree", "add", "-b", "linked", linked}); err != nil {
		t.Fatalf("worktree add: %v", err)
	}
	return linked
}

// TestStoreLFSObject_linkedWorktreeUsesTheCommonDir checks that a linked worktree stores an object in the common git directory, where git-lfs reads it.
func TestStoreLFSObject_linkedWorktreeUsesTheCommonDir(t *testing.T) {
	dir := initTestRepo(t)
	linked := linkedWorktree(t, dir)
	const oid = "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393"

	if err := StoreLFSObject(linked, oid, []byte("artifact")); err != nil {
		t.Fatalf("StoreLFSObject() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "lfs", "objects", oid[:2], oid[2:4], oid)); err != nil {
		t.Errorf("object is not in the common git directory: %v", err)
	}
	for _, from := range []string{linked, dir} {
		if got, err := ReadLFSObject(from, oid); err != nil || string(got) != "artifact" {
			t.Errorf("ReadLFSObject(%s) = %q, %v, want the stored object", from, got, err)
		}
	}
}

// TestReadLFSObject_oldPlaceOfALinkedWorktree checks that an object that older code stored in the git directory of a linked worktree is read.
func TestReadLFSObject_oldPlaceOfALinkedWorktree(t *testing.T) {
	dir := initTestRepo(t)
	linked := linkedWorktree(t, dir)
	const oid = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	old := filepath.Join(dir, ".git", "worktrees", "linked", "lfs", "objects", oid[:2], oid[2:4])
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, oid), []byte("older"), 0o444); err != nil {
		t.Fatal(err)
	}

	if got, err := ReadLFSObject(linked, oid); err != nil || string(got) != "older" {
		t.Errorf("ReadLFSObject() = %q, %v, want the object of the old place", got, err)
	}
}

// TestBuildLFSBatchURL checks the batch endpoint built from each remote URL shape.
func TestBuildLFSBatchURL(t *testing.T) {
	tests := []struct{ name, repoURL, want string }{
		{"plain https", "https://github.com/user/repo", "https://github.com/user/repo.git/info/lfs/objects/batch"},
		{"already dot git", "https://github.com/user/repo.git", "https://github.com/user/repo.git/info/lfs/objects/batch"},
		{"trailing slash", "https://github.com/user/repo/", "https://github.com/user/repo.git/info/lfs/objects/batch"},
		{"host only", "https://host:8080", "https://host:8080/info/lfs/objects/batch"},
		{"host only trailing slash", "https://host:8080/", "https://host:8080/info/lfs/objects/batch"},
		{"host with port and repo", "https://host:8080/user/repo", "https://host:8080/user/repo.git/info/lfs/objects/batch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildLFSBatchURL(tt.repoURL); got != tt.want {
				t.Errorf("buildLFSBatchURL(%q) = %q, want %q", tt.repoURL, got, tt.want)
			}
		})
	}
}

// lfsBatchServer serves one batch response and one download payload.
func lfsBatchServer(t *testing.T, batch func(downloadURL string) any, payload []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/download", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
		if err := json.NewEncoder(w).Encode(batch(server.URL + "/download")); err != nil {
			t.Errorf("encode batch response: %v", err)
		}
	})
	return server
}

// TestFetchLFSObject checks that a batch response with a download action yields the object.
func TestFetchLFSObject(t *testing.T) {
	payload := []byte("downloaded artifact")
	server := lfsBatchServer(t, func(downloadURL string) any {
		return map[string]any{"objects": []map[string]any{{
			"oid":     "abc",
			"size":    len(payload),
			"actions": map[string]any{"download": map[string]any{"href": downloadURL, "header": map[string]string{"X-Test": "1"}}},
		}}}
	}, payload)

	got, err := FetchLFSObject(protocol.Address(server.URL+"/user/repo"), "abc", int64(len(payload)))
	if err != nil {
		t.Fatalf("FetchLFSObject() error = %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("FetchLFSObject() = %q, want %q", got, payload)
	}
}

// TestFetchLFSObject_serverFailures checks the batch responses that yield no object.
func TestFetchLFSObject_serverFailures(t *testing.T) {
	tests := []struct {
		name    string
		batch   func(string) any
		wantErr string
	}{
		{
			name:    "no objects",
			batch:   func(string) any { return map[string]any{"objects": []map[string]any{}} },
			wantErr: "no objects",
		},
		{
			name: "object error",
			batch: func(string) any {
				return map[string]any{"objects": []map[string]any{{"oid": "abc", "error": map[string]any{"code": 404, "message": "not found"}}}}
			},
			wantErr: "not found",
		},
		{
			name: "no download action",
			batch: func(string) any {
				return map[string]any{"objects": []map[string]any{{"oid": "abc", "actions": map[string]any{}}}}
			},
			wantErr: "no download action",
		},
		{
			name:    "not an object",
			batch:   func(string) any { return "" },
			wantErr: "decode lfs batch response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := lfsBatchServer(t, tt.batch, nil)
			_, err := FetchLFSObject(protocol.Address(server.URL+"/user/repo"), "abc", 3)
			if err == nil {
				t.Fatal("FetchLFSObject() error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

// TestFetchLFSObject_batchStatus checks that a non-200 batch response reports its status.
func TestFetchLFSObject_batchStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))
	defer server.Close()

	_, err := FetchLFSObject(protocol.Address(server.URL+"/user/repo"), "abc", 3)
	if err == nil || !strings.Contains(err.Error(), "410") {
		t.Errorf("FetchLFSObject() error = %v, want it to report status 410", err)
	}
}

// TestFetchLFSObject_downloadStatus checks that a failing download reports its status.
func TestFetchLFSObject_downloadStatus(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/download", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"objects":[{"oid":"abc","actions":{"download":{"href":"` + server.URL + `/download"}}}]}`))
	})

	_, err := FetchLFSObject(protocol.Address(server.URL+"/user/repo"), "abc", 3)
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("FetchLFSObject() error = %v, want it to report status 500", err)
	}
}

// TestFetchLFSObject_unreachable checks that a dead endpoint reports a request error.
func TestFetchLFSObject_unreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	if _, err := FetchLFSObject(protocol.Address(url+"/user/repo"), "abc", 3); err == nil {
		t.Error("FetchLFSObject() error = nil against a closed server")
	}
}

// TestGetGitCredentials_unparseableURL checks that a malformed URL reports no credentials.
func TestGetGitCredentials_unparseableURL(t *testing.T) {
	if _, _, ok := getGitCredentials("http://[::1"); ok {
		t.Error("getGitCredentials() ok = true for an unparseable URL")
	}
}

// TestDownloadsDir checks that the reported directory exists.
func TestDownloadsDir(t *testing.T) {
	dir := DownloadsDir()
	if dir == "" {
		t.Fatal("DownloadsDir() = empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("DownloadsDir() = %q, which does not exist: %v", dir, err)
	}
	if !info.IsDir() {
		t.Errorf("DownloadsDir() = %q, which is not a directory", dir)
	}
}

// TestIsLFSAvailable checks that the probe follows the lfs version command.
func TestIsLFSAvailable(t *testing.T) {
	restore := SetExecutor(mockExecutor(func(args []string) (*ExecResult, error, bool) {
		if len(args) > 0 && args[0] == "lfs" {
			return &ExecResult{Stdout: "git-lfs/3.5.1"}, nil, true
		}
		return nil, nil, false
	}))
	available := IsLFSAvailable()
	restore()
	if !available {
		t.Error("IsLFSAvailable() = false when git lfs version succeeds")
	}

	restore = SetExecutor(mockExecutor(func(args []string) (*ExecResult, error, bool) {
		if len(args) > 0 && args[0] == "lfs" {
			return nil, errMock, true
		}
		return nil, nil, false
	}))
	defer restore()
	if IsLFSAvailable() {
		t.Error("IsLFSAvailable() = true when git lfs version fails")
	}
}

// TestPushLFS_remoteOfThePush checks that the push sends the given refs to the given remote in one git lfs call, with a long deadline.
func TestPushLFS_remoteOfThePush(t *testing.T) {
	var calls [][]string
	var timeLeft time.Duration
	restore := SetExecutor(func(ctx context.Context, _ string, args []string) (*ExecResult, error) {
		calls = append(calls, args)
		if deadline, ok := ctx.Deadline(); ok {
			timeLeft = time.Until(deadline)
		}
		return &ExecResult{}, nil
	})
	defer restore()

	refs := []string{"refs/gitmsg/release/1.0.0/artifacts", "refs/gitmsg/release/2.0.0/artifacts"}
	if err := PushLFS(context.Background(), t.TempDir(), "backup", refs); err != nil {
		t.Fatalf("PushLFS() error = %v", err)
	}
	want := "lfs push backup refs/gitmsg/release/1.0.0/artifacts refs/gitmsg/release/2.0.0/artifacts"
	if len(calls) != 1 || strings.Join(calls[0], " ") != want {
		t.Fatalf("git calls = %v, want one call %q", calls, want)
	}
	if timeLeft < 10*time.Minute {
		t.Errorf("deadline of the upload = %v, want more than 10 minutes", timeLeft)
	}
}

// TestPushLFS_failureGivesTheGitError checks that a failed upload returns the error of git with its output.
func TestPushLFS_failureGivesTheGitError(t *testing.T) {
	failure := &GitError{Op: "git lfs push", Err: ErrGitExec, Stdout: "(missing) app.bin", Code: 2}
	restore := SetExecutor(func(context.Context, string, []string) (*ExecResult, error) {
		return nil, failure
	})
	defer restore()

	err := PushLFS(context.Background(), t.TempDir(), "backup", []string{"refs/gitmsg/release/1.0.0/artifacts"})
	var gitErr *GitError
	if !errors.As(err, &gitErr) || gitErr.Stdout != "(missing) app.bin" {
		t.Errorf("PushLFS() error = %v, want the git error with its output", err)
	}
}

// TestPushLFS_deadlineGivesTheTimeout checks that an upload past its deadline returns an error that holds the deadline.
func TestPushLFS_deadlineGivesTheTimeout(t *testing.T) {
	restore := SetExecutor(func(context.Context, string, []string) (*ExecResult, error) {
		return nil, &GitError{Op: "git lfs push", Err: ErrGitExec, Stdout: "Uploading LFS objects:  10% (1/10)", Code: -1}
	})
	defer restore()
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	err := PushLFS(ctx, t.TempDir(), "backup", []string{"refs/gitmsg/release/1.0.0/artifacts"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("PushLFS() error = %v, want the deadline", err)
	}
}

// TestAbsoluteGitDir_equalsTheLFSRead checks that AbsoluteGitDir gives what git rev-parse --path-format=absolute --git-dir gives, the read of the old place of an LFS object, in a work tree, a subdirectory, a linked worktree, the .git directory, a bare repository and a work tree through a symlink, and that both fail outside a repository.
func TestAbsoluteGitDir_equalsTheLFSRead(t *testing.T) {
	t.Parallel()
	repo := initTestRepo(t)
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(t.TempDir(), "bare.git")
	if _, err := ExecGit(repo, []string{"init", "-q", "--bare", bare}); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{repo, sub, linkedWorktree(t, repo), filepath.Join(repo, ".git"), bare, link, t.TempDir()} {
		out, gitErr := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-dir").Output()
		want := ""
		if gitErr == nil {
			want = strings.TrimSpace(string(out))
		}
		if got, err := AbsoluteGitDir(dir); got != want || (err == nil) != (gitErr == nil) {
			t.Errorf("%s: AbsoluteGitDir() = %q, %v, git rev-parse --path-format=absolute --git-dir gives %q, %v", dir, got, err, want, gitErr)
		}
	}
}
