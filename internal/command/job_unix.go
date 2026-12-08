//go:build !windows

package command

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

type processOwner struct{ cmd *exec.Cmd }

func prepare(cmd *exec.Cmd) (processOwner, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return processOwner{cmd}, nil
}
func (p processOwner) attach(_ *exec.Cmd) error { return nil }
func (p processOwner) resume(_ *exec.Cmd) error { return nil }
func (p processOwner) stop(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
func (p processOwner) close() { _ = p.stop(p.cmd) }
