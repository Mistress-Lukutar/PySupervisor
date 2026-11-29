// File:    proc.go
// Brief:   Child process launch bound to a Windows Job Object (whole-tree kill).
// Author:  Mistress-Lukutar
// Date:    2026-11-30
// Version: v0.1.0

package proc

import (
	"fmt"
	"io"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Spec describes one child process launch.
type Spec struct {
	CommandLine string    // full Windows command line, already quoted
	Cwd         string    // working directory ("" = inherit)
	Stdout      io.Writer // child stdout sink, drained asynchronously; nil = discard
	Stderr      io.Writer // child stderr sink, drained asynchronously; nil = discard
}

// Process is a launched child tree bound to its own Job Object. The job has
// KILL_ON_JOB_CLOSE set, so terminating (or crashing) the supervisor kills
// the whole child tree — including grandchildren spawned by .bat launchers.
type Process struct {
	Pid  uint32
	job  windows.Handle
	proc windows.Handle
}

// Start creates the process suspended inside a fresh job object, then
// resumes it. Stdout/stderr pipes are drained on background goroutines.
func Start(spec Spec) (*Process, error) {
	outR, outW, err := inheritablePipe()
	if err != nil {
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	errR, errW, err := inheritablePipe()
	if err != nil {
		closeHandle(outR)
		closeHandle(outW)
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	stdin, err := nulHandle()
	if err != nil {
		closeHandle(outR)
		closeHandle(outW)
		closeHandle(errR)
		closeHandle(errW)
		return nil, fmt.Errorf("create stdin nul handle: %w", err)
	}

	si := windows.StartupInfo{
		Flags:     windows.STARTF_USESTDHANDLES,
		StdInput:  stdin,
		StdOutput: outW,
		StdErr:    errW,
	}
	cmdp, err := windows.UTF16PtrFromString(spec.CommandLine)
	if err != nil {
		return nil, fmt.Errorf("command line %q: %w", spec.CommandLine, err)
	}
	var cwdp *uint16
	if spec.Cwd != "" {
		if cwdp, err = windows.UTF16PtrFromString(spec.Cwd); err != nil {
			return nil, fmt.Errorf("cwd %q: %w", spec.Cwd, err)
		}
	}

	var pi windows.ProcessInformation
	err = windows.CreateProcess(
		nil, cmdp, nil, nil, true,
		windows.CREATE_SUSPENDED|windows.CREATE_NO_WINDOW,
		nil, cwdp, &si, &pi,
	)
	// Parent copies of the child-side handles are not needed anymore.
	closeHandle(outW)
	closeHandle(errW)
	closeHandle(stdin)
	if err != nil {
		closeHandle(outR)
		closeHandle(errR)
		return nil, fmt.Errorf("create process %q: %w", spec.CommandLine, err)
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		closeHandle(pi.Process)
		closeHandle(pi.Thread)
		closeHandle(outR)
		closeHandle(errR)
		return nil, fmt.Errorf("create job object: %w", err)
	}
	if err := setKillOnClose(job); err != nil {
		windows.TerminateJobObject(job, 1)
		closeHandle(job)
		windows.TerminateProcess(pi.Process, 1)
		closeHandle(pi.Process)
		closeHandle(pi.Thread)
		closeHandle(outR)
		closeHandle(errR)
		return nil, err
	}
	// The process is still suspended, so it cannot have spawned any
	// children yet: the whole tree is guaranteed to land in the job.
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateJobObject(job, 1)
		closeHandle(job)
		windows.TerminateProcess(pi.Process, 1)
		closeHandle(pi.Process)
		closeHandle(pi.Thread)
		closeHandle(outR)
		closeHandle(errR)
		return nil, fmt.Errorf("assign to job object: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateJobObject(job, 1)
		closeHandle(job)
		closeHandle(pi.Process)
		closeHandle(pi.Thread)
		closeHandle(outR)
		closeHandle(errR)
		return nil, fmt.Errorf("resume suspended process: %w", err)
	}

	p := &Process{Pid: pi.ProcessId, job: job, proc: pi.Process}
	closeHandle(pi.Thread) // no longer needed after resume
	if spec.Stdout != nil {
		go drain(outR, spec.Stdout)
	} else {
		closeHandle(outR)
	}
	if spec.Stderr != nil {
		go drain(errR, spec.Stderr)
	} else {
		closeHandle(errR)
	}
	return p, nil
}

// Wait blocks until the child tree exits and returns its exit code.
func (p *Process) Wait() (uint32, error) {
	event, err := windows.WaitForSingleObject(p.proc, windows.INFINITE)
	if err != nil {
		return 1, fmt.Errorf("wait for pid %d: %w", p.Pid, err)
	}
	if event != windows.WAIT_OBJECT_0 {
		return 1, fmt.Errorf("unexpected wait state %d for pid %d", event, p.Pid)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.proc, &code); err != nil {
		return 1, fmt.Errorf("get exit code for pid %d: %w", p.Pid, err)
	}
	return code, nil
}

// Terminate kills the whole child tree via the job object.
func (p *Process) Terminate(exitCode uint32) error {
	return windows.TerminateJobObject(p.job, exitCode)
}

// Close releases all handles. Call only after Wait has returned.
// Close is idempotent.
func (p *Process) Close() {
	p.closeHandle(&p.proc)
	p.closeHandle(&p.job)
}

func (p *Process) closeHandle(h *windows.Handle) {
	if *h != 0 {
		_ = windows.CloseHandle(*h)
		*h = 0
	}
}

func closeHandle(h windows.Handle) {
	if h != 0 {
		_ = windows.CloseHandle(h)
	}
}

// setKillOnClose configures the job to terminate all its processes when the
// last job handle is closed (i.e. when the supervisor dies).
func setKillOnClose(job windows.Handle) error {
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		return fmt.Errorf("configure job kill-on-close: %w", err)
	}
	return nil
}

// inheritablePipe returns a pipe whose write end is inherited by the child.
func inheritablePipe() (read, write windows.Handle, err error) {
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.InheritHandle = 1
	if err := windows.CreatePipe(&read, &write, &sa, 0); err != nil {
		return 0, 0, err
	}
	// CreatePipe applied inheritability to both ends; only the child-side
	// write end must stay inheritable.
	if err := windows.SetHandleInformation(read, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		closeHandle(read)
		closeHandle(write)
		return 0, 0, fmt.Errorf("clear pipe read-end inherit flag: %w", err)
	}
	return read, write, nil
}

// nulHandle opens NUL as an inheritable stdin replacement.
func nulHandle() (windows.Handle, error) {
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.InheritHandle = 1
	namep, err := windows.UTF16PtrFromString("NUL")
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(
		namep, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &sa,
		windows.OPEN_EXISTING, 0, 0,
	)
	if err != nil {
		return 0, err
	}
	return h, nil
}

// drain copies the pipe into w until the child exits (pipe EOF).
// Runs on its own goroutine; the read end handle is consumed here.
func drain(read windows.Handle, w io.Writer) {
	defer closeHandle(read)
	var buf [8192]byte
	for {
		var n uint32
		err := windows.ReadFile(read, buf[:], &n, nil)
		if n > 0 {
			// A logging failure must not break the drain loop: keep
			// reading so the pipe cannot fill up and deadlock the child.
			_, _ = w.Write(buf[:n])
		}
		if err != nil {
			return // ERROR_BROKEN_PIPE when the child exits
		}
	}
}
