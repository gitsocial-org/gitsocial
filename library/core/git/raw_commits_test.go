// raw_commits_test.go - Tests of the reader of raw GPG and SSH commits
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

const rawSSHSignature = "-----BEGIN SSH SIGNATURE-----\nU1NIU0lH\n-----END SSH SIGNATURE-----\n"

// TestReadRawCommits_exactBytes: the reader gives each commit, and the payload and the signature with no trim, the first email of the author and committer lines, and the hash as given with the full object name of a commit with one gpgsig or gpgsig-sha256 header that holds a GPG signature, and of a commit with one gpgsig header that holds an SSH signature.
func TestReadRawCommits_exactBytes(t *testing.T) {
	dir := initTestRepo(t)
	tree := "tree " + emptyTree + "\n"
	headers := tree + "author Ada <ada@example.com> 1700000000 +0000\ncommitter Bob <Bob@Example.com> 1700000000 +0000\n"
	body := "\ntwo newlines\n\n"
	gpg := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", rawGPGSignature)+"mergetag object x\n type commit\n"+body)
	ssh := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", rawSSHSignature)+"mergetag object x\n type commit\n"+body)
	twoHeaders := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsig", rawGPGSignature)+signatureHeader("gpgsig-sha256", rawGPGSignature)+body)
	unsigned := writeRawObject(t, dir, "commit", headers+body)
	otherName := writeRawObject(t, dir, "commit", headers+signatureHeader("gpgsigx", rawGPGSignature)+body)
	otherHeader := headers + signatureHeader("gpgsigx", "x\ny\n")
	withOther := writeRawObject(t, dir, "commit", otherHeader+signatureHeader("gpgsig", rawGPGSignature)+body)
	twoEmails := tree + "author Eve <first@example.com> <last@example.com> 1700000000 +0000\ncommitter Eve <first@example.com> <last@example.com> 1700000000 +0000\n"
	eve := writeRawObject(t, dir, "commit", twoEmails+signatureHeader("gpgsig", rawGPGSignature)+body)
	blob := writeRawObject(t, dir, "blob", "a blob\n\n")
	missing := strings.Repeat("e", 40)
	all, err := ReadRawCommits(dir, []string{blob, gpg[:12], missing, ssh, twoHeaders, unsigned, otherName, withOther, eve, gpg})
	if err != nil {
		t.Fatalf("ReadRawCommits() error = %v", err)
	}
	if len(all) != 8 {
		t.Fatalf("ReadRawCommits() = %d commits, want each of the 8 commits and not the blob or the missing hash: %+v", len(all), all)
	}
	var commits []RawCommit
	for _, c := range all {
		if c.Kind == GPGSignature {
			commits = append(commits, c)
		}
	}
	if got := all[1]; got.Hash != ssh || got.Kind != SSHSignature || string(got.Payload) != headers+"mergetag object x\n type commit\n"+body || got.Signature != rawSSHSignature || got.AuthorEmail != "ada@example.com" || got.CommitterEmail != "Bob@Example.com" {
		t.Errorf("SSH commit = %+v, want %s of the kind SSHSignature with its exact payload, signature and emails", got, ssh)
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
		if got.Hash != w.hash || len(got.Name) != 40 || !strings.HasPrefix(got.Name, w.hash) {
			t.Errorf("commit %d: hash = %q, name %q, want %q as given and its full name", i, got.Hash, got.Name, w.hash)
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

// TestReadRawCommits_kinds: each commit that the directory holds has its kind, a payload and a signature only for a GPG and an SSH commit, and its emails; a blob and a hash that the directory does not hold are not in the result. An SSH commit has the signature header of the object format: gpgsig in a SHA-1 repository, gpgsig-sha256 in a SHA-256 repository.
func TestReadRawCommits_kinds(t *testing.T) {
	headers := "tree " + emptyTree + "\nauthor Ada <ada@example.com> 1700000000 +0000\ncommitter Ada <ada@example.com> 1700000000 +0000\n"
	body := "\nmessage\n"
	armor := func(kind string) string {
		return "-----BEGIN " + kind + "-----\n\nAAAA\n-----END " + kind + "-----\n"
	}
	type row struct {
		name, raw string
		kind      SignatureKind
	}
	check := func(dir string, rows []row) {
		hashes := make([]string, 0, 2+len(rows))
		hashes = append(hashes, writeRawObject(t, dir, "blob", "a blob\n"), strings.Repeat("e", 40))
		for _, row := range rows {
			hashes = append(hashes, writeRawObject(t, dir, "commit", row.raw))
		}
		commits, err := ReadRawCommits(dir, hashes)
		if err != nil || len(commits) != len(rows) {
			t.Fatalf("ReadRawCommits() = %+v, %v, want %d commits", commits, err, len(rows))
		}
		for i, row := range rows {
			got := commits[i]
			if got.Hash != hashes[i+2] || got.Kind != row.kind {
				t.Errorf("%s: hash %s, kind %d, want %s, kind %d", row.name, got.Hash, got.Kind, hashes[i+2], row.kind)
			}
			if kept := row.kind == GPGSignature || row.kind == SSHSignature; kept != (len(got.Payload) > 0) || kept != (got.Signature != "") {
				t.Errorf("%s: payload %q, signature %q, want both only for a GPG and an SSH commit", row.name, got.Payload, got.Signature)
			}
			if got.AuthorEmail != "ada@example.com" || got.CommitterEmail != "ada@example.com" {
				t.Errorf("%s: emails %q, %q, want ada@example.com", row.name, got.AuthorEmail, got.CommitterEmail)
			}
		}
	}
	check(initTestRepo(t), []row{
		{"no signature", headers + body, NoSignature},
		{"another header name", headers + signatureHeader("gpgsigx", rawGPGSignature) + body, NoSignature},
		{"gpgsig", headers + signatureHeader("gpgsig", rawGPGSignature) + body, GPGSignature},
		{"gpgsig-sha256", headers + signatureHeader("gpgsig-sha256", rawGPGSignature) + body, GPGSignature},
		{"SSH", headers + signatureHeader("gpgsig", armor("SSH SIGNATURE")) + body, SSHSignature},
		{"SSH under gpgsig-sha256", headers + signatureHeader("gpgsig-sha256", armor("SSH SIGNATURE")) + body, OtherSignature},
		{"two SSH headers", headers + signatureHeader("gpgsig", armor("SSH SIGNATURE")) + signatureHeader("gpgsig", armor("SSH SIGNATURE")) + body, OtherSignature},
		{"SSH and GPG", headers + signatureHeader("gpgsig", armor("SSH SIGNATURE")) + signatureHeader("gpgsig-sha256", rawGPGSignature) + body, OtherSignature},
		{"SSH with text before the armor", headers + signatureHeader("gpgsig", "x\n"+armor("SSH SIGNATURE")) + body, OtherSignature},
		{"X.509", headers + signatureHeader("gpgsig", armor("SIGNED MESSAGE")) + body, OtherSignature},
		{"an armor of another type", headers + signatureHeader("gpgsig", armor("PGP MESSAGE")) + body, OtherSignature},
		{"two headers", headers + signatureHeader("gpgsig", rawGPGSignature) + signatureHeader("gpgsig-sha256", rawGPGSignature) + body, OtherSignature},
	})
	sha256Dir := t.TempDir()
	if _, err := ExecGit(sha256Dir, []string{"init", "-q", "--object-format=sha256"}); err != nil {
		t.Skipf("no SHA-256 repository: %v", err)
	}
	check(sha256Dir, []row{
		{"SHA-256: SSH under gpgsig-sha256", headers + signatureHeader("gpgsig-sha256", armor("SSH SIGNATURE")) + body, SSHSignature},
		{"SHA-256: SSH under gpgsig", headers + signatureHeader("gpgsig", armor("SSH SIGNATURE")) + body, OtherSignature},
		{"SHA-256: GPG under gpgsig", headers + signatureHeader("gpgsig", rawGPGSignature) + body, GPGSignature},
		{"SHA-256: GPG under gpgsig-sha256", headers + signatureHeader("gpgsig-sha256", rawGPGSignature) + body, GPGSignature},
	})
}
