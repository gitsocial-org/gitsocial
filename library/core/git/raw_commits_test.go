// raw_commits_test.go - Tests of the reader of raw GPG commits
package git

import (
	"bytes"
	"strings"
	"testing"
)

// writeRawObject writes a raw object of the type to the repository at dir with no format check and returns its hash.
func writeRawObject(t *testing.T, dir, kind, raw string) string {
	t.Helper()
	hash, err := execGitWithStdin(dir, []string{"hash-object", "--literally", "-t", kind, "-w", "--stdin"}, raw)
	if err != nil {
		t.Fatalf("write the %s object: %v", kind, err)
	}
	return hash
}

const rawGPGSignature = "-----BEGIN PGP SIGNATURE-----\n\niHUEABYKAB0WIQQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n=AAAA\n-----END PGP SIGNATURE-----\n"

// signatureHeader returns the signature as a header of the name, each line after the first with one space in front.
func signatureHeader(name, signature string) string {
	return name + " " + strings.ReplaceAll(strings.TrimSuffix(signature, "\n"), "\n", "\n ") + "\n"
}

// TestReadRawCommits_exactBytes: the reader gives the payload and the signature with no trim, the first email of the author and committer lines, and the hash as given, only for a commit with one gpgsig or gpgsig-sha256 header that holds a GPG signature.
func TestReadRawCommits_exactBytes(t *testing.T) {
	dir := initTestRepo(t)
	tree := "tree " + emptyTree + "\n"
	headers := tree + "author Ada <ada@example.com> 1700000000 +0000\ncommitter Bob <Bob@Example.com> 1700000000 +0000\n"
	body := "\ntwo newlines\n\n"
	gpg := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", rawGPGSignature)+"mergetag object x\n type commit\n"+body)
	ssh := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", "-----BEGIN SSH SIGNATURE-----\nU1NIU0lH\n-----END SSH SIGNATURE-----\n")+body)
	twoHeaders := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", rawGPGSignature)+signatureHeader("gpgsig-sha256", rawGPGSignature)+body)
	unsigned := writeRawObject(t, dir, "commit", headers+body)
	otherName := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsigx", rawGPGSignature)+body)
	otherHeader := headers + signatureHeader("gpgsigx", "x\ny\n")
	withOther := writeRawObject(t, dir, "commit", otherHeader+signatureHeader("gpgsig", rawGPGSignature)+body)
	twoEmails := tree + "author Eve <first@example.com> <last@example.com> 1700000000 +0000\ncommitter Eve <first@example.com> <last@example.com> 1700000000 +0000\n"
	eve := writeRawObject(t, dir, "commit", twoEmails+signatureHeader("gpgsig", rawGPGSignature)+body)
	blob := writeRawObject(t, dir, "blob", "a blob\n\n")
	missing := strings.Repeat("e", 40)
	commits, err := ReadRawCommits(dir, []string{blob, gpg[:12], missing, ssh, twoHeaders, unsigned, otherName, withOther, eve, gpg})
	if err != nil {
		t.Fatalf("ReadRawCommits() error = %v", err)
	}
	want := []struct {
		hash, payload, author, committer string
	}{
		{gpg[:12], headers + "mergetag object x\n type commit\n" + body, "ada@example.com", "Bob@Example.com"},
		{withOther, otherHeader + body, "ada@example.com", "Bob@Example.com"},
		{eve, twoEmails + body, "first@example.com", "first@example.com"},
		{gpg, headers + "mergetag object x\n type commit\n" + body, "ada@example.com", "Bob@Example.com"},
	}
	if len(commits) != len(want) {
		t.Fatalf("ReadRawCommits() = %d commits, want %d: %+v", len(commits), len(want), commits)
	}
	for i, w := range want {
		got := commits[i]
		if got.Hash != w.hash {
			t.Errorf("commit %d: hash = %q, want %q as given", i, got.Hash, w.hash)
		}
		if !bytes.Equal(got.Payload, []byte(w.payload)) {
			t.Errorf("commit %d: payload = %q, want %q", i, got.Payload, w.payload)
		}
		if got.Signature != rawGPGSignature {
			t.Errorf("commit %d: signature = %q, want %q", i, got.Signature, rawGPGSignature)
		}
		if got.AuthorEmail != w.author || got.CommitterEmail != w.committer {
			t.Errorf("commit %d: emails = %q, %q, want %q, %q", i, got.AuthorEmail, got.CommitterEmail, w.author, w.committer)
		}
	}
	if none, err := ReadRawCommits(dir, nil); err != nil || len(none) != 0 {
		t.Errorf("ReadRawCommits(nil) = %v, %v, want no commit", none, err)
	}
}
