//go:build windows

package command

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const stillActive = 259

func TestRunOwnsAnImmediateChildOnCancellation(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestCommandProcessHelper")
	cmd.Env = append(os.Environ(), "MIDDEN_COMMAND_HELPER=parent", "MIDDEN_COMMAND_CHILD_PID="+pidFile)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cmd) }()

	pid := waitForPID(t, pidFile)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context cancellation; helper output: %s", err, output.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for processActive(uint32(pid)) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if processActive(uint32(pid)) {
		t.Fatalf("immediate child %d survived cancellation", pid)
	}
}

func TestPrepareStartsSuspendedWithoutDiscardingAttributes(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/c", "exit", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	owner, err := prepare(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.close()
	if !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_SUSPENDED == 0 {
		t.Fatalf("SysProcAttr = %#v, want preserved attributes plus CREATE_SUSPENDED", cmd.SysProcAttr)
	}
}

func TestCommandProcessHelper(t *testing.T) {
	if os.Getenv("MIDDEN_COMMAND_HELPER") == "" {
		return
	}
	if os.Getenv("MIDDEN_COMMAND_HELPER") == "parent" {
		child := exec.Command(os.Args[0], "-test.run=TestCommandProcessHelper")
		child.Env = append(os.Environ(), "MIDDEN_COMMAND_HELPER=child")
		if err := child.Start(); err != nil {
			_, _ = os.Stderr.WriteString(err.Error())
			os.Exit(2)
		}
		if err := os.WriteFile(os.Getenv("MIDDEN_COMMAND_CHILD_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0600); err != nil {
			os.Exit(3)
		}
	}
	time.Sleep(time.Minute)
	os.Exit(0)
}

func waitForPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("helper did not record its child PID in %s", path)
	return 0
}

func processActive(pid uint32) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	var status uint32
	return windows.GetExitCodeProcess(handle, &status) == nil && status == stillActive
}
