// raw_commits.go - The reader of raw GPG commits: the exact payload and signature of each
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

// RawCommit is a commit with one GPG signature: the bytes that the signature covers and the signature itself.
type RawCommit struct {
	Hash           string // the name as the caller gave it
	Payload        []byte // the raw commit with no signature header
	Signature      string // the armored signature, the value of the signature header
	AuthorEmail    string
	CommitterEmail string
}

// ReadRawCommits reads the hashes with one git cat-file process and returns each GPG commit, in the order of the hashes; a hash that the directory does not hold and a commit that is not a GPG commit are not in the result.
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
	cmd.Env = gitEnv(os.Environ(), testing.Testing())
	cmd.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, &GitError{Op: "git " + strings.Join(args, " "), Args: args, Err: ErrGitExec, Stderr: strings.TrimSpace(stderr.String())}
	}
	return parseBatchCommits(bufio.NewReader(&stdout), names)
}

// parseBatchCommits reads one answer of git cat-file --batch for each name and keeps each GPG commit.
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
		if commit, ok := splitGPGCommit(content[:size]); ok {
			commit.Hash = name
			commits = append(commits, commit)
		}
	}
	return commits, nil
}

// splitGPGCommit removes each gpgsig and gpgsig-sha256 header from a raw commit, and reports a GPG commit when it has one such header and the header holds an armored GPG signature.
func splitGPGCommit(raw []byte) (RawCommit, bool) {
	var commit RawCommit
	var signature strings.Builder
	headers, inSignature := 0, false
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
			_, value, _ := bytes.Cut(line, []byte(" "))
			signature.Write(value)
		default:
			inSignature = false
			commit.Payload = append(commit.Payload, line...)
			readHeaderEmail(&commit, string(line))
		}
	}
	commit.Signature = signature.String()
	return commit, headers == 1 && strings.HasPrefix(commit.Signature, gpgSignatureStart)
}

// isSignatureHeader reports whether the header line has the name gpgsig or gpgsig-sha256, the two names that git reads as a signature.
func isSignatureHeader(line []byte) bool {
	name, _, _ := bytes.Cut(bytes.TrimSuffix(line, []byte("\n")), []byte(" "))
	return string(name) == "gpgsig" || string(name) == "gpgsig-sha256"
}

// readHeaderEmail sets the author or committer email of the commit from its header line, the text between the first < and the next >, as git reads it.
func readHeaderEmail(commit *RawCommit, line string) {
	name, value, _ := strings.Cut(line, " ")
	target := map[string]*string{"author": &commit.AuthorEmail, "committer": &commit.CommitterEmail}[name]
	if target == nil || *target != "" {
		return
	}
	start := strings.Index(value, "<")
	if start < 0 {
		return
	}
	if end := strings.Index(value[start:], ">"); end > 0 {
		*target = value[start+1 : start+end]
	}
}
