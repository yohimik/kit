package config

import (
	"errors"
	"io"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	scriptArgumentIndex = 2
	isHandleInheritable = false
	// Read one line before the script can start children. Closing stdin
	// without sending the line aborts the script if job assignment fails.
	waitForJob  = "read -r _kit_job_ready || exit 2\nunset _kit_job_ready\n"
	startScript = "\n"
)

func runShell(cmd *exec.Cmd) (err error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer func() {
		// The last handle closes after Wait, killing any surviving children.
		if closeErr := windows.CloseHandle(job); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}

	cmd.Args[scriptArgumentIndex] = waitForJob + cmd.Args[scriptArgumentIndex]
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = assignShell(job, uint32(cmd.Process.Pid))
	if err == nil {
		_, err = io.WriteString(input, startScript)
	}
	if closeErr := input.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	waitErr := cmd.Wait()
	if err != nil {
		return errors.Join(err, waitErr)
	}
	return waitErr
}

func assignShell(job windows.Handle, pid uint32) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, isHandleInheritable, pid)
	if err != nil {
		return err
	}
	err = windows.AssignProcessToJobObject(job, process)
	return errors.Join(err, windows.CloseHandle(process))
}
