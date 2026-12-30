package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	ownerPIDEnv = "ONEATATIME_OWNER_PID"

	ioctlDarwinTIOCGETA = 0x40487413
	ioctlLinuxTCGETS    = 0x5401
)

var (
	heartbeatInterval           = 60 * time.Second
	diagOut           io.Writer = os.Stderr
)

type holderInfo struct {
	pid       int
	startUnix int64
	label     string
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// Catch SIGPIPE via Go's handler (never signal.Ignore, which children inherit as SIG_IGN)
	// before any diagnostic write so a closed stderr pipe never kills the wrapper early.
	sigpipeCh := make(chan os.Signal, 1)
	signal.Notify(sigpipeCh, syscall.SIGPIPE)
	defer signal.Stop(sigpipeCh)

	if len(args) == 0 {
		printUsage()
		return 2
	}

	label := buildLabel(args[0])

	lockDir, lockPath, holderPath, err := statePaths()
	if err != nil {
		diagf("oneatatime: warning: running without lock: %v\n", err)
		return runChild(args, label, 0, false)
	}

	lockFile, err := openLockFile(lockDir, lockPath)
	if err != nil {
		diagf("oneatatime: warning: running without lock: %v\n", err)
		return runChild(args, label, 0, false)
	}

	locked, waited, nested, err := acquireLock(lockFile, holderPath)
	if nested {
		_ = lockFile.Close()
		return execDirect(args)
	}
	if err != nil || !locked {
		_ = lockFile.Close()
		diagf("oneatatime: warning: running without lock: %v\n", err)
		return runChild(args, label, 0, false)
	}

	if err := writeHolder(lockDir, holderPath, os.Getpid(), time.Now().Unix(), label); err != nil {
		_ = lockFile.Close()
		diagf("oneatatime: warning: running without lock: %v\n", err)
		return runChild(args, label, waited, false)
	}

	// LIFO defer order guarantees holder is removed while the lock is still held,
	// and lockFile.Close() releases the flock afterward.
	defer func() {
		_ = lockFile.Close()
	}()
	defer func() {
		_ = os.Remove(holderPath)
	}()

	return runChild(args, label, waited, true)
}

func printUsage() {
	diagf(`usage: oneatatime <command> [args...]

Serialize command runs across processes using a per-user lock (~/.local/state/oneatatime/lock).

Examples:
  Makefile:  $(ONEATATIME) go test ./...
  Shell:     ${ONEATATIME-} npm test
  Bypass:    ONEATATIME= make test
`)
}

func diagf(format string, args ...any) {
	_, _ = fmt.Fprintf(diagOut, format, args...)
}

func statePaths() (dir, lockPath, holderPath string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", "", err
	}
	dir = filepath.Join(home, ".local", "state", "oneatatime")
	return dir, filepath.Join(dir, "lock"), filepath.Join(dir, "holder"), nil
}

func openLockFile(lockDir, lockPath string) (*os.File, error) {
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
}

func flockRetry(fd int, how int) error {
	for {
		err := syscall.Flock(fd, how)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		return err
	}
}

func acquireLock(lockFile *os.File, holderPath string) (locked bool, waited time.Duration, nested bool, err error) {
	fd := int(lockFile.Fd())
	err = flockRetry(fd, syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return true, 0, false, nil
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
		return false, 0, false, err
	}

	if isNestedInvocation(holderPath) {
		return false, 0, true, nil
	}

	waitStart := time.Now()
	printWaitMessage(holderPath, 0, false)

	stopCh := make(chan struct{})
	var wg sync.WaitGroup
	if heartbeatInterval > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(heartbeatInterval)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					printWaitMessage(holderPath, time.Since(waitStart), true)
				}
			}
		}()
	}

	err = flockRetry(fd, syscall.LOCK_EX)
	close(stopCh)
	wg.Wait()

	if err != nil {
		return false, 0, false, err
	}
	return true, time.Since(waitStart), false, nil
}

func printWaitMessage(holderPath string, waited time.Duration, isHeartbeat bool) {
	h, ok := readHolder(holderPath)
	if isHeartbeat {
		if ok {
			age := time.Since(time.Unix(h.startUnix, 0))
			diagf("oneatatime: still waiting (%s) for pid %d (%s): %s\n",
				formatSpan(waited), h.pid, formatSpan(age), h.label)
		} else {
			diagf("oneatatime: still waiting (%s) for another run\n", formatSpan(waited))
		}
		return
	}
	if ok {
		age := time.Since(time.Unix(h.startUnix, 0))
		diagf("oneatatime: waiting for pid %d (%s): %s\n",
			h.pid, formatSpan(age), h.label)
	} else {
		diagf("oneatatime: waiting for another run\n")
	}
}

func isNestedInvocation(holderPath string) bool {
	ownerStr := os.Getenv(ownerPIDEnv)
	if ownerStr == "" {
		return false
	}
	ownerPID, err := strconv.Atoi(ownerStr)
	if err != nil || ownerPID <= 0 {
		return false
	}
	h, ok := readHolder(holderPath)
	if !ok || h.pid != ownerPID {
		return false
	}
	return pidAlive(ownerPID)
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func resolveCommand(name string) (path string, exitCode int, err error) {
	if name == "" {
		return "", 127, exec.ErrNotFound
	}
	if bin, err := exec.LookPath(name); err == nil {
		return bin, 0, nil
	} else {
		if strings.Contains(name, "/") {
			fi, statErr := os.Stat(name)
			if statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) || errors.Is(statErr, syscall.ENOENT) || errors.Is(statErr, syscall.ENOTDIR) {
					return "", 127, statErr
				}
				return "", 126, statErr
			}
			if fi.IsDir() {
				return "", 126, &os.PathError{Op: "exec", Path: name, Err: syscall.EISDIR}
			}
			return "", 126, err
		}

		if errors.Is(err, exec.ErrDot) {
			return "", 126, err
		}

		var permErr error
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if dir == "" {
				dir = "."
			}
			cand := filepath.Join(dir, name)
			fi, statErr := os.Stat(cand)
			if statErr == nil {
				if fi.IsDir() {
					return "", 126, &os.PathError{Op: "exec", Path: cand, Err: syscall.EISDIR}
				}
				return "", 126, &os.PathError{Op: "exec", Path: cand, Err: syscall.EACCES}
			}
			if permErr == nil && !errors.Is(statErr, os.ErrNotExist) && !errors.Is(statErr, syscall.ENOENT) && !errors.Is(statErr, syscall.ENOTDIR) {
				permErr = statErr
			}
		}
		if permErr != nil {
			return "", 126, permErr
		}
		return "", 127, err
	}
}

func execDirect(args []string) int {
	bin, code, err := resolveCommand(args[0])
	if err != nil {
		diagf("oneatatime: %s: %v\n", args[0], err)
		return code
	}
	err = syscall.Exec(bin, args, os.Environ())
	diagf("oneatatime: %s: %v\n", args[0], err)
	return startErrorExitCode(err)
}

func runChild(args []string, label string, waited time.Duration, setOwnerPID bool) int {
	runStart := time.Now()
	if waited >= 100*time.Millisecond {
		diagf("oneatatime: running %s (waited %s)\n", label, formatSpan(waited))
	} else {
		diagf("oneatatime: running %s\n", label)
	}

	bin, code, err := resolveCommand(args[0])
	if err != nil {
		diagf("oneatatime: %s: %v\n", args[0], err)
		return code
	}

	cmd := exec.Command(bin, args[1:]...)
	cmd.Args[0] = args[0]
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if setOwnerPID {
		cmd.Env = setEnv(os.Environ(), ownerPIDEnv, strconv.Itoa(os.Getpid()))
	} else {
		cmd.Env = stripEnv(os.Environ(), ownerPIDEnv)
	}

	// Preserve inherited SIG_IGN for SIGHUP and SIGINT so nohup/background jobs keep
	// POSIX ignore semantics. Go's runtime installs its own SIGTERM handler before main()
	// (unlike SIGHUP/SIGINT), so signal.Ignored(syscall.SIGTERM) is always false without cgo;
	// therefore SIGTERM is always caught and forwarded to the child.
	// Using signal.Notify (never signal.Ignore) ensures children reset caught signals to SIG_DFL on exec.
	caught := []os.Signal{syscall.SIGTERM}
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT} {
		if !signal.Ignored(sig) {
			caught = append(caught, sig)
		}
	}
	sigCh := make(chan os.Signal, 8)
	signal.Notify(sigCh, caught...)

	if err := cmd.Start(); err != nil {
		signal.Stop(sigCh)
		diagf("oneatatime: %s: %v\n", args[0], err)
		return startErrorExitCode(err)
	}

	stdinTTY := isTTY(os.Stdin.Fd())
	sigDone := make(chan struct{})
	var sigWg sync.WaitGroup
	sigWg.Add(1)
	go func(proc *os.Process) {
		defer sigWg.Done()
		for {
			select {
			case <-sigDone:
				return
			case sig := <-sigCh:
				if sig == syscall.SIGINT && stdinTTY {
					continue
				}
				_ = proc.Signal(sig)
			}
		}
	}(cmd.Process)

	waitErr := cmd.Wait()

	signal.Stop(sigCh)
	close(sigDone)
	sigWg.Wait()

	wall := time.Since(runStart)
	exitCode := waitExitCode(waitErr, cmd.ProcessState)

	var userTime, sysTime time.Duration
	if cmd.ProcessState != nil {
		userTime = cmd.ProcessState.UserTime()
		sysTime = cmd.ProcessState.SystemTime()
	}

	if waited >= 100*time.Millisecond {
		diagf("oneatatime: exit %d — real %s user %s sys %s (waited %s)\n",
			exitCode, formatSpan(wall), formatSpan(userTime), formatSpan(sysTime), formatSpan(waited))
	} else {
		diagf("oneatatime: exit %d — real %s user %s sys %s\n",
			exitCode, formatSpan(wall), formatSpan(userTime), formatSpan(sysTime))
	}

	return exitCode
}

func startErrorExitCode(err error) int {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
		return 127
	}
	return 126
}

func waitExitCode(waitErr error, state *os.ProcessState) int {
	if waitErr == nil {
		return 0
	}
	if state != nil {
		if ws, ok := state.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ws.ExitStatus()
		}
	}
	return 1
}

func buildLabel(cmdArg string) string {
	prog := filepath.Base(cmdArg)
	if cmdArg == "" || prog == "." || prog == string(filepath.Separator) {
		prog = cmdArg
	}
	prog = sanitizeLabelPart(prog)

	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		return prog
	}
	return formatLabel(cwd, prog)
}

func formatLabel(cwd, prog string) string {
	clean := filepath.Clean(cwd)
	if clean == "" || clean == "." {
		return prog
	}
	if clean == string(filepath.Separator) {
		return sanitizeLabelPart(clean) + " · " + prog
	}
	base := filepath.Base(clean)
	parentDir := filepath.Dir(clean)
	if parentDir == string(filepath.Separator) || parentDir == "." || parentDir == clean {
		return sanitizeLabelPart(base) + " · " + prog
	}
	parent := filepath.Base(parentDir)
	return sanitizeLabelPart(parent+"/"+base) + " · " + prog
}

func sanitizeLabelPart(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func writeHolder(dir, holderPath string, pid int, startUnix int64, label string) error {
	tmp, err := os.CreateTemp(dir, "holder.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := fmt.Fprintf(tmp, "%d %d %s\n", pid, startUnix, label); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, holderPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readHolder(holderPath string) (holderInfo, bool) {
	data, err := os.ReadFile(holderPath)
	if err != nil {
		return holderInfo{}, false
	}
	line := strings.TrimRight(string(data), "\r\n")
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	pidStr, rest, ok := strings.Cut(line, " ")
	if !ok {
		return holderInfo{}, false
	}
	startStr, label, ok := strings.Cut(rest, " ")
	if !ok || label == "" {
		return holderInfo{}, false
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return holderInfo{}, false
	}
	startUnix, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || startUnix <= 0 {
		return holderInfo{}, false
	}
	return holderInfo{
		pid:       pid,
		startUnix: startUnix,
		label:     label,
	}, true
}

func stripEnv(environ []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if strings.HasPrefix(kv, prefix) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func setEnv(environ []string, key, value string) []string {
	return append(stripEnv(environ, key), key+"="+value)
}

func formatSpan(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	tenths := int64(math.Round(d.Seconds() * 10))
	if tenths < 600 {
		return fmt.Sprintf("%d.%ds", tenths/10, tenths%10)
	}
	secTenths := tenths % 600
	totalMins := tenths / 600
	if totalMins < 60 {
		return fmt.Sprintf("%dm%02d.%ds", totalMins, secTenths/10, secTenths%10)
	}
	mins := totalMins % 60
	hours := totalMins / 60
	return fmt.Sprintf("%dh%02dm%02d.%ds", hours, mins, secTenths/10, secTenths%10)
}

func isTTY(fd uintptr) bool {
	var req uintptr
	switch runtime.GOOS {
	case "darwin":
		req = ioctlDarwinTIOCGETA
	case "linux":
		req = ioctlLinuxTCGETS
	default:
		return false
	}
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&termios)))
	return errno == 0
}
