// Package command bounds the lifetime of a local tool and its descendants.
package command

import (
	"context"
	"os/exec"
	"time"
)

func Run(ctx context.Context, cmd *exec.Cmd) error {
	owner, err := prepare(cmd)
	if err != nil {
		return err
	}
	defer owner.close()
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error { return owner.stop(cmd) }
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := owner.attach(cmd); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	if err := owner.resume(cmd); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
