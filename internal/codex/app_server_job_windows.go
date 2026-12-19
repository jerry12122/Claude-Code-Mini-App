//go:build windows

package codex

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// Windows SDK ProcThreadAttributeValue(13, FALSE, TRUE, FALSE)。
	procThreadAttributeJobList = 0x0002000D
	appServerJobLimit          = 256
)

func startAppServerProcess(binPath, cwd string, env []string, stdin, stdout *os.File) (appServerProcess, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return appServerProcess{}, err
	}
	process, err := launchAppServerInJob(binPath, cwd, env, stdin, stdout, job)
	if err != nil {
		return appServerProcess{}, errors.Join(err, windows.CloseHandle(job))
	}
	return process, nil
}

func setAppServerJobLimit(job windows.Handle, limit uint32) error {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
	limits.BasicLimitInformation.ActiveProcessLimit = limit
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	return err
}

func launchAppServerInJob(binPath, cwd string, env []string, stdin, stdout *os.File, job windows.Handle) (appServerProcess, error) {
	if err := setAppServerJobLimit(job, appServerJobLimit); err != nil {
		return appServerProcess{}, err
	}
	binPath, err := exec.LookPath(binPath)
	if err != nil {
		return appServerProcess{}, err
	}
	binPath, err = filepath.Abs(binPath)
	if err != nil {
		return appServerProcess{}, err
	}
	executable, err := windows.UTF16PtrFromString(binPath)
	if err != nil {
		return appServerProcess{}, err
	}
	argv, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{binPath, "app-server"}))
	if err != nil {
		return appServerProcess{}, err
	}
	var workDir *uint16
	if cwd != "" {
		workDir, err = windows.UTF16PtrFromString(cwd)
		if err != nil {
			return appServerProcess{}, err
		}
	}

	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return appServerProcess{}, err
	}
	defer devnull.Close()
	var inherited [3]windows.Handle
	for i, f := range []*os.File{stdin, stdout, devnull} {
		current := windows.CurrentProcess()
		if err := windows.DuplicateHandle(current, windows.Handle(f.Fd()), current, &inherited[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return appServerProcess{}, err
		}
		defer windows.CloseHandle(inherited[i])
	}

	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return appServerProcess{}, err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&inherited[0]), unsafe.Sizeof(inherited)); err != nil {
		return appServerProcess{}, err
	}
	// 由 CreateProcess 在子程序開始執行前完成指派。平台拒絕此屬性時不另啟程序。
	if err := attrs.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return appServerProcess{}, err
	}
	var startup windows.StartupInfoEx
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES
	startup.StdInput, startup.StdOutput, startup.StdErr = inherited[0], inherited[1], inherited[2]
	startup.ProcThreadAttributeList = attrs.List()
	if env == nil {
		env = codexEnv(nil)
	}
	envBlock := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP)
	err = windows.CreateProcess(executable, argv, nil, nil, true, flags, &envBlock[0], workDir, &startup.StartupInfo, &pi)
	runtime.KeepAlive(attrs)
	if err != nil {
		return appServerProcess{}, err
	}
	_ = windows.CloseHandle(pi.Thread)

	stop := sync.OnceValue(func() error {
		return shutdownAppServerJob(job)
	})
	return appServerProcess{
		pid:    int(pi.ProcessId),
		wait:   func() error { return waitAppServerProcess(pi.Process) },
		stop:   stop,
		finish: stop,
	}, nil
}

func waitAppServerProcess(handle windows.Handle) (err error) {
	defer func() { err = errors.Join(err, windows.CloseHandle(handle)) }()
	status, err := windows.WaitForSingleObject(handle, windows.INFINITE)
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("Codex app-server 等待程序狀態 %d", status)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("exit status %d", code)
	}
	return nil
}

func openAppServerJobProcess(pid uint32) (windows.Handle, error) {
	return windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
}

func shutdownAppServerJob(job windows.Handle) (err error) {
	defer func() { err = errors.Join(err, windows.CloseHandle(job)) }()
	// 先把上限縮為 1。只要 Job 還有成員，成員再建立的程序就無法加入後執行。
	// Job handle 是私有的，無法從樹外加入新的程序。
	limitErr := setAppServerJobLimit(job, 1)
	var processes struct {
		Assigned, Listed uint32
		IDs              [appServerJobLimit]uintptr
	}
	listErr := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&processes)), uint32(unsafe.Sizeof(processes)), nil)
	var handles []windows.Handle
	defer func() {
		for _, handle := range handles {
			_ = windows.CloseHandle(handle)
		}
	}()
	deadline := time.Now().Add(time.Second)
	retryUntil := time.Now().Add(120 * time.Millisecond)
	proofErr := errors.Join(limitErr, listErr)
	if listErr == nil {
		// 成員剛結束時，Job 內的 Assigned 計數可能暫時大於仍可列舉的 Listed PID 數；真正超過上限時才會突破 IDs 容量。
		if processes.Assigned > uint32(len(processes.IDs)) || processes.Listed > uint32(len(processes.IDs)) {
			proofErr = errors.Join(proofErr, errors.New("Codex app-server 的程序樹超過上限"))
		} else {
			for _, pid := range processes.IDs[:processes.Listed] {
				handle, err := openAppServerJobProcess(uint32(pid))
				// Retry denial briefly while the private Job still owns its members.
				// The rest of the deadline is reserved for observing signaled handles.
				for errors.Is(err, windows.ERROR_ACCESS_DENIED) && time.Now().Before(retryUntil) {
					time.Sleep(min(10*time.Millisecond, time.Until(retryUntil)))
					handle, err = openAppServerJobProcess(uint32(pid))
				}
				if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
					continue
				}
				if err != nil {
					proofErr = errors.Join(proofErr, err)
					continue
				}
				handles = append(handles, handle)
			}
		}
	}
	// 即使列舉或開啟成員失敗，仍用 Job 權限終止整棵樹。Job 計數為零可能早於程序 handle signaled。
	if err := windows.TerminateJobObject(job, 1); err != nil {
		return errors.Join(proofErr, err)
	}
	for _, handle := range handles {
		waitMS := uint32(max(0, time.Until(deadline)/time.Millisecond))
		status, err := windows.WaitForSingleObject(handle, waitMS)
		if err != nil {
			proofErr = errors.Join(proofErr, err)
		} else if status != windows.WAIT_OBJECT_0 {
			proofErr = errors.Join(proofErr, errors.New("等待 Codex app-server 後代退出逾時"))
		}
	}
	return proofErr
}
