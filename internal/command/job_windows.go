//go:build windows

package command

import (
	"fmt"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processOwner struct{ handle windows.Handle }

func prepare(cmd *exec.Cmd) (processOwner, error) {
	attributes := syscall.SysProcAttr{}
	if cmd.SysProcAttr != nil {
		attributes = *cmd.SysProcAttr
	}
	// The parent cannot create an unowned child while its primary thread is suspended.
	attributes.CreationFlags |= windows.CREATE_SUSPENDED
	cmd.SysProcAttr = &attributes

	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return processOwner{}, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	if _, err := windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(handle)
		return processOwner{}, err
	}
	return processOwner{handle}, nil
}
func (p processOwner) attach(cmd *exec.Cmd) error {
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	return windows.AssignProcessToJobObject(p.handle, handle)
}

func (p processOwner) resume(cmd *exec.Cmd) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err := windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != uint32(cmd.Process.Pid) {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(thread)
		_, err = windows.ResumeThread(thread)
		return err
	}
	return fmt.Errorf("find suspended primary thread for process %d: %w", cmd.Process.Pid, err)
}
func (p processOwner) stop(_ *exec.Cmd) error { return windows.TerminateJobObject(p.handle, 1) }
func (p processOwner) close() {
	if p.handle == 0 {
		return
	}
	_ = windows.TerminateJobObject(p.handle, 0)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var accounting struct {
			TotalUser, TotalKernel, PeriodUser, PeriodKernel                 int64
			PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
		}
		if err := windows.QueryInformationJobObject(p.handle, 1, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil || accounting.ActiveProcesses == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	windows.CloseHandle(p.handle)
}
