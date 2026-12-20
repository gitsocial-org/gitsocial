//go:build !windows

// signing_process_test.go - Tests of the git process that can sign: its environment, its session and its wait
package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestSigningCommand_environment: the signing process has the two askpass variables, no GPG_TTY, a session of its own and a wait delay; the test reads the command value, because a test process has no terminal.
func TestSigningCommand_environment(t *testing.T) {
	t.Setenv("GPG_TTY", "/dev/ttys999")
	t.Setenv("SSH_ASKPASS", "/usr/local/bin/askpass")
	cmd := signingCommand(context.Background(), t.TempDir(), []string{"version"})
	for _, want := range []string{"SSH_ASKPASS=/usr/bin/false", "SSH_ASKPASS_REQUIRE=force"} {
		if !slices.Contains(cmd.Env, want) {
			t.Errorf("the environment has no %s", want)
		}
	}
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "GPG_TTY=") || entry == "SSH_ASKPASS=/usr/local/bin/askpass" {
			t.Errorf("the environment has %s", entry)
		}
	}
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Errorf("SysProcAttr = %+v, want a session of its own", cmd.SysProcAttr)
	}
	if cmd.WaitDelay <= 0 {
		t.Errorf("WaitDelay = %v, want a wait delay", cmd.WaitDelay)
	}
}

// TestCommitIndex_signingCommand: the git commit of CommitIndex runs as the signing process: a hook of the commit sees the askpass variables, no GPG_TTY and another process group than the test.
func TestCommitIndex_signingCommand(t *testing.T) {
	t.Setenv("GPG_TTY", "/dev/ttys999")
	dir := initTestRepo(t)
	out := filepath.Join(t.TempDir(), "hook")
	hook := "#!/bin/sh\n{ echo \"$SSH_ASKPASS\"; echo \"$SSH_ASKPASS_REQUIRE\"; echo \"${GPG_TTY-none}\"; ps -o pgid= -p $$; } > " + out + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StageFiles(dir, []string{"file"}); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitIndex(dir, "a commit"); err != nil {
		t.Fatalf("CommitIndex() error = %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("the hook did not run: %v", err)
	}
	lines := strings.Fields(string(data))
	if len(lines) != 4 || lines[0] != "/usr/bin/false" || lines[1] != "force" || lines[2] != "none" {
		t.Fatalf("the hook saw %q, want the askpass variables and no GPG_TTY", lines)
	}
	if pgid, _ := strconv.Atoi(lines[3]); pgid == syscall.Getpgrp() {
		t.Errorf("the hook is in the process group %d of the test, want a session of its own", pgid)
	}
}

// TestCommitTree_signingProgramDoesNotAnswer: a signing program that does not answer and holds the pipe ends the call at the git timeout, the program does not stay alive, and the error says that it did not answer, with no unlock hint.
func TestCommitTree_signingProgramDoesNotAnswer(t *testing.T) {
	dir := initTestRepo(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	program := filepath.Join(t.TempDir(), "sign.sh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 12\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"gpg.format", "ssh"}, {"user.signingkey", "key"}, {"gpg.ssh.program", program}} {
		if _, err := ExecGit(dir, []string{"config", pair[0], pair[1]}); err != nil {
			t.Fatal(err)
		}
	}
	defer SetTimeout(gitTimeout)
	SetTimeout(2 * time.Second)
	start := time.Now()
	_, err := CommitTree(dir, TreeCommit{Tree: EmptyTreeHash, Message: "no answer", Signing: Signed})
	if elapsed := time.Since(start); elapsed > 6*time.Second {
		t.Errorf("CommitTree took %v, want the end at the timeout of 2s", elapsed)
	}
	if !errors.Is(err, ErrSign) || !strings.Contains(err.Error(), "the signing program did not answer in 2s") || strings.Contains(err.Error(), "unlock") {
		t.Errorf("CommitTree() error = %v, want ErrSign that says that the signing program did not answer in 2s, with no unlock hint", err)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the signing program did not start: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	for deadline := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL) // the test stops the program that the call left
			t.Fatalf("the signing program %d is alive after the call", pid)
		}
	}
}
