// raw_commits.go - The reader of raw commits: the kind of signature of each, and the exact payload and signature of a GPG or an SSH commit
package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// gpgSignatureStart is the first line of an armored GPG signature.
const gpgSignatureStart = "-----BEGIN PGP SIGNATURE-----\n"

// sshSignatureStart is the first line of an armored SSH signature.
const sshSignatureStart = "-----BEGIN SSH SIGNATURE-----\n"

// SignatureKind is the kind of signature of a raw commit.
type SignatureKind int

// The kinds of signature: no signature header, one GPG signature, each other signature (X.509, more than one header, an armor of another type, SSH under the header of the other object format), and one SSH signature under the header of the object format.
const (
	NoSignature SignatureKind = iota
	GPGSignature
	OtherSignature
	SSHSignature
)

// RawCommit is a commit with the kind of its signature; a GPG or an SSH commit also has the bytes that the signature covers and the signature itself.
type RawCommit struct {
	Hash           string // the name as the caller gave it
	Name           string // the full object name that git gives for it
	Kind           SignatureKind
	Payload        []byte // the raw commit with no signature header, only for a GPG or an SSH commit
	Signature      string // the armored signature, the value of the signature header, only for a GPG or an SSH commit
	AuthorEmail    string
	CommitterEmail string
	CommitterTime  int64 // seconds since the epoch, 0 for a time that does not parse
	Parents        int
}

// ReadRawCommits reads the hashes with one git cat-file process and returns each commit with its kind, in the order of the hashes; a hash that the directory does not hold, an ambiguous name and an object that is not a commit are not in the result, and a partial clone fetches no absent object.
func ReadRawCommits(dir string, hashes []string) ([]RawCommit, error) {
	names := make([]string, 0, len(hashes))
	for _, hash := range hashes {
		if hash != "" && !strings.ContainsAny(hash, "\r\n") {
			names = append(names, hash)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	args := []string{"cat-file", "--batch"}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(gitEnv(os.Environ(), testing.Testing()), "GIT_NO_LAZY_FETCH=1")
	cmd.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, &GitError{Op: "git " + strings.Join(args, " "), Args: args, Err: ErrGitExec, Stderr: strings.TrimSpace(stderr.String())}
	}
	return parseBatchCommits(bufio.NewReader(&stdout), names)
}

// parseBatchCommits reads one answer of git cat-file --batch for each name and keeps each commit.
func parseBatchCommits(out *bufio.Reader, names []string) ([]RawCommit, error) {
	var commits []RawCommit
	for _, name := range names {
		header, err := out.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("read cat-file answer of %s: %w", name, err)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("read cat-file size of %s: %w", name, err)
		}
		content := make([]byte, size+1)
		if _, err := io.ReadFull(out, content); err != nil {
			return nil, fmt.Errorf("read object %s: %w", name, err)
		}
		if fields[1] != "commit" {
			continue
		}
		commit := splitCommit(content[:size], sshHeaderOf(fields[0]))
		commit.Hash, commit.Name = name, fields[0]
		commits = append(commits, commit)
	}
	return commits, nil
}

// sshHeaderOf returns the signature header that git reads for an SSH signature of the object: gpgsig for a SHA-1 name, gpgsig-sha256 for a SHA-256 name.
func sshHeaderOf(objectName string) string {
	switch len(objectName) {
	case 40:
		return "gpgsig"
	case 64:
		return "gpgsig-sha256"
	}
	return ""
}

// splitCommit removes each gpgsig and gpgsig-sha256 header from a raw commit and gives its kind: a GPG commit has one such header that holds an armored GPG signature, and an SSH commit has one header of the name sshHeader that holds an armored SSH signature.
func splitCommit(raw []byte, sshHeader string) RawCommit {
	var commit RawCommit
	var signature strings.Builder
	headers, inSignature, name := 0, false, ""
	for rest := raw; len(rest) > 0; {
		end := bytes.IndexByte(rest, '\n') + 1
		if end == 0 {
			end = len(rest)
		}
		line := rest[:end]
		rest = rest[end:]
		switch {
		case line[0] == '\n':
			commit.Payload = append(append(commit.Payload, line...), rest...)
			rest = nil
		case line[0] == ' ' && inSignature:
			signature.Write(line[1:])
		case isSignatureHeader(line):
			headers++
			inSignature = true
			header, value, _ := bytes.Cut(line, []byte(" "))
			name = string(header)
			signature.Write(value)
		default:
			inSignature = false
			commit.Payload = append(commit.Payload, line...)
			readHeader(&commit, string(line))
		}
	}
	commit.Signature = signature.String()
	switch {
	case headers == 0:
		commit.Kind = NoSignature
	case headers == 1 && strings.HasPrefix(commit.Signature, gpgSignatureStart):
		commit.Kind = GPGSignature
		return commit
	case headers == 1 && name == sshHeader && strings.HasPrefix(commit.Signature, sshSignatureStart):
		commit.Kind = SSHSignature
		return commit
	default:
		commit.Kind = OtherSignature
	}
	commit.Payload, commit.Signature = nil, ""
	return commit
}

// isSignatureHeader reports whether the header line has the name gpgsig or gpgsig-sha256, the two names that git reads as a signature.
func isSignatureHeader(line []byte) bool {
	name, _, _ := bytes.Cut(bytes.TrimSuffix(line, []byte("\n")), []byte(" "))
	return string(name) == "gpgsig" || string(name) == "gpgsig-sha256"
}

// readHeader counts a parent line, and sets the author or committer email of the commit from its header line, the text between the first < and the next >, as git reads it, and the committer time after it.
func readHeader(commit *RawCommit, line string) {
	name, value, _ := strings.Cut(line, " ")
	if name == "parent" {
		commit.Parents++
		return
	}
	target := map[string]*string{"author": &commit.AuthorEmail, "committer": &commit.CommitterEmail}[name]
	if target == nil || *target != "" {
		return
	}
	start := strings.Index(value, "<")
	if start < 0 {
		return
	}
	end := strings.Index(value[start:], ">")
	if end <= 0 {
		return
	}
	*target = value[start+1 : start+end]
	if fields := strings.Fields(value[start+end+1:]); name == "committer" && len(fields) > 0 {
		commit.CommitterTime, _ = strconv.ParseInt(fields[0], 10, 64) // a time that does not parse is 0
	}
}
