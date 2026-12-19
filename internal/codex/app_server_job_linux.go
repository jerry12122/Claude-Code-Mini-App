//go:build linux

package codex

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
	"golang.org/x/sys/unix"
)

func startAppServerProcess(binPath, cwd string, env []string, stdin, stdout *os.File) (appServerProcess, error) {
	if err := checkAppServerProc(); err != nil {
		return appServerProcess{}, err
	}
	cmd := exec.Command(binPath, "app-server")
	cmd.Dir = cwd
	cmd.Env = env
	if env == nil {
		cmd.Env = codexEnv(nil)
	}
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.Stdin, cmd.Stdout = stdin, stdout
	if err := cmd.Start(); err != nil {
		return appServerProcess{}, err
	}
	pid := cmd.Process.Pid
	stop := sync.OnceValue(func() error { return stopAppServerGroup(pid) })
	return appServerProcess{
		pid: pid,
		wait: func() error {
			// Keep the leader unreaped until the last group signal and exit check.
			// Its PID pins the group ID even when the leader exits before a child.
			var info unix.Siginfo
			var err error
			for {
				err = unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
				if !errors.Is(err, unix.EINTR) {
					break
				}
			}
			_ = stop() // finish reuses and reports the recorded cleanup result.
			return errors.Join(err, cmd.Wait())
		},
		stop:   stop,
		finish: stop,
	}, nil
}

func checkAppServerProc() error {
	// /proc must show this PID namespace for the exit check below.
	self, err := os.Readlink("/proc/self")
	if err != nil || self != strconv.Itoa(os.Getpid()) {
		return errors.New("Codex Plan 需要目前程序命名空間的 /proc 才能驗證程序退出")
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	found := false
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[4] != "/proc" || fields[len(fields)-3] != "proc" {
			continue
		}
		found = true
		for _, option := range strings.Split(fields[len(fields)-1], ",") {
			if value, ok := strings.CutPrefix(option, "hidepid="); ok && value != "off" && value != "0" {
				return errors.New("Codex Plan 需要可檢查所屬程序的 /proc（hidepid 已啟用）")
			}
		}
	}
	if !found {
		return errors.New("Codex Plan 找不到可用於驗證程序退出的 /proc")
	}
	return nil
}

func stopAppServerGroup(pid int) error {
	if err := proc.KillTree(pid); err != nil {
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		return err
	}
	deadline := time.Now().Add(time.Second)
	group := strconv.Itoa(pid)
	for {
		live, err := appServerGroupHasLiveMembers(group, deadline)
		if err != nil || !live {
			return err
		}
		time.Sleep(min(5*time.Millisecond, time.Until(deadline)))
	}
}

func appServerGroupHasLiveMembers(group string, deadline time.Time) (bool, error) {
	procs, err := os.Open("/proc")
	if err != nil {
		return false, err
	}
	defer procs.Close()
	for {
		names, err := procs.Readdirnames(64)
		if err != nil {
			if len(names) == 0 && errors.Is(err, io.EOF) {
				return false, nil
			}
			return false, err
		}
		for _, name := range names {
			if !time.Now().Before(deadline) {
				return false, errors.New("等待 Codex app-server 程序群組退出逾時")
			}
			if _, err := strconv.Atoi(name); err != nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join("/proc", name, "stat"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return false, err
			}
			stat := string(raw)
			end := strings.LastIndexByte(stat, ')')
			fields := strings.Fields(stat[end+1:])
			if end < 0 || len(fields) < 3 {
				return false, fmt.Errorf("無法驗證程序 %s 的群組狀態", name)
			}
			// Zombies and dead tasks have exited. They may still await reaping.
			if fields[2] == group && fields[0] != "Z" && fields[0] != "X" {
				return true, nil
			}
		}
	}
}
