package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

const testHelperEnv = "ONEATATIME_TEST_HELPER"

var builtBin string

func TestMain(m *testing.M) {
	switch os.Getenv(testHelperEnv) {
	case "cpuburn":
		runCPUBurnHelper()
		os.Exit(0)
	case "exec_default_sigs":
		runExecDefaultSigsHelper()
		os.Exit(126)
	}

	dir, err := os.MkdirTemp("", "oneatatime-testbin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	binPath := filepath.Join(dir, "oneatatime")
	src := "./oneatatime.go"
	if _, statErr := os.Stat(src); statErr != nil {
		src = "./bin/oneatatime.go"
	}
	cmd := exec.Command("go", "build", "-o", binPath, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(dir)
		fmt.Fprintf(os.Stderr, "go build failed: %v\n%s\n", err, string(out))
		os.Exit(1)
	}
	builtBin = binPath
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func runCPUBurnHelper() {
	start := time.Now()
	var acc uint64
	for time.Since(start) < 200*time.Millisecond {
		for i := uint64(0); i < 100000; i++ {
			acc += i * 31
		}
	}
	if acc == 0 {
		fmt.Println(acc)
	}
}

func runExecDefaultSigsHelper() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "exec_default_sigs: missing target argv")
		os.Exit(2)
	}
	// Install Go's caught signal handler (overriding any inherited SIG_IGN from nohup/daemon harnesses).
	// Do NOT call signal.Reset here, because Go's Reset restores startup SIG_IGN for SIGHUP;
	// leaving signals caught causes POSIX execve(2) to reset them to SIG_DFL in the exec'd binary.
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)

	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, testHelperEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	if err := syscall.Exec(os.Args[1], os.Args[1:], env); err != nil {
		fmt.Fprintf(os.Stderr, "exec_default_sigs: %v\n", err)
		os.Exit(126)
	}
}

func testBinary(t *testing.T) string {
	t.Helper()
	return builtBin
}

func cmdWithTimeout(t *testing.T, timeout time.Duration, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	return exec.CommandContext(ctx, name, args...)
}

func isolatedEnv(home string, extra ...string) []string {
	overrides := make(map[string]struct{}, len(extra)+2)
	overrides["HOME="] = struct{}{}
	overrides[ownerPIDEnv+"="] = struct{}{}
	for _, kv := range extra {
		if idx := strings.IndexByte(kv, '='); idx >= 0 {
			overrides[kv[:idx+1]] = struct{}{}
		}
	}

	env := make([]string, 0, len(os.Environ())+len(extra)+2)
	for _, kv := range os.Environ() {
		if idx := strings.IndexByte(kv, '='); idx >= 0 {
			if _, skip := overrides[kv[:idx+1]]; skip {
				continue
			}
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home)
	env = append(env, extra...)
	return env
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %s", path)
}

func touchFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("ok\n"), 0o600); err != nil {
		t.Fatalf("touchFile(%s): %v", path, err)
	}
}

func waitForOutput(t *testing.T, buf *lockedBuffer, substr string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), substr) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for output %q; got:\n%s", substr, buf.String())
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestZeroArgsAndFlagPassthrough(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()

	// Zero args -> exit 2 with usage text on stderr.
	cmd := cmdWithTimeout(t, 5*time.Second, bin)
	cmd.Env = isolatedEnv(home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		t.Fatalf("expected exit 2, got err=%v stderr=%q", err, stderr.String())
	}
	for _, want := range []string{
		"usage: oneatatime <command> [args...]",
		"$(ONEATATIME)",
		"${ONEATATIME-}",
		"ONEATATIME= make test",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("usage output missing %q:\n%s", want, stderr.String())
		}
	}

	// Flags like -h, --help, -v are passed straight through to child command.
	cmd2 := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `printf '%s|%s|%s' "$1" "$2" "$3"`, "_", "-h", "--help", "-v")
	cmd2.Env = isolatedEnv(home)
	var out2, err2 bytes.Buffer
	cmd2.Stdout = &out2
	cmd2.Stderr = &err2
	if err := cmd2.Run(); err != nil {
		t.Fatalf("flag passthrough failed: %v\nstderr=%s", err, err2.String())
	}
	if out2.String() != "-h|--help|-v" {
		t.Fatalf("unexpected stdout: got %q, want %q", out2.String(), "-h|--help|-v")
	}

	// Leading flag as argv[0] is NOT intercepted by oneatatime either.
	cmd3 := cmdWithTimeout(t, 5*time.Second, bin, "--help")
	cmd3.Env = isolatedEnv(home)
	var err3 bytes.Buffer
	cmd3.Stderr = &err3
	err = cmd3.Run()
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 127 {
		t.Fatalf("expected exit 127 for missing --help binary, got err=%v stderr=%q", err, err3.String())
	}
}

func TestCrossDirectoryAndTmpdirMutualExclusion(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	dirA := filepath.Join(t.TempDir(), "projA", "subA")
	dirB := filepath.Join(t.TempDir(), "projB", "subB")
	tmpA := t.TempDir()
	tmpB := t.TempDir()
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}

	readyFile := filepath.Join(home, "a.ready")
	releaseFile := filepath.Join(home, "a.release")
	logFile := filepath.Join(home, "order.log")

	cmdA := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
		`echo A_START >> "$LOG"; touch "$READY"; while [ ! -f "$RELEASE" ]; do sleep 0.01; done; echo A_END >> "$LOG"`)
	cmdA.Dir = dirA
	cmdA.Env = isolatedEnv(home, "TMPDIR="+tmpA, "LOG="+logFile, "READY="+readyFile, "RELEASE="+releaseFile)
	var errA bytes.Buffer
	cmdA.Stderr = &errA
	if err := cmdA.Start(); err != nil {
		t.Fatal(err)
	}

	waitForFile(t, readyFile, 5*time.Second)

	cmdB := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
		`echo B_START >> "$LOG"; echo B_END >> "$LOG"`)
	cmdB.Dir = dirB
	cmdB.Env = isolatedEnv(home, "TMPDIR="+tmpB, "LOG="+logFile)
	var errB lockedBuffer
	cmdB.Stderr = &errB
	if err := cmdB.Start(); err != nil {
		touchFile(t, releaseFile)
		t.Fatal(err)
	}

	// Synchronize on B actually waiting, then hold past the 100ms display threshold before releasing A.
	waitForOutput(t, &errB, "oneatatime: waiting for pid ", 5*time.Second)
	time.Sleep(120 * time.Millisecond)
	touchFile(t, releaseFile)

	if err := cmdA.Wait(); err != nil {
		t.Fatalf("cmdA failed: %v\n%s", err, errA.String())
	}
	if err := cmdB.Wait(); err != nil {
		t.Fatalf("cmdB failed: %v\n%s", err, errB.String())
	}

	gotLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	wantLog := "A_START\nA_END\nB_START\nB_END\n"
	if string(gotLog) != wantLog {
		t.Fatalf("overlap detected!\ngot:\n%s\nwant:\n%s", string(gotLog), wantLog)
	}

	stderrB := errB.String()
	if !strings.Contains(stderrB, "oneatatime: waiting for pid ") {
		t.Errorf("expected waiting message in B stderr, got:\n%s", stderrB)
	}
	if !strings.Contains(stderrB, "projA/subA · sh") {
		t.Errorf("expected holder label projA/subA · sh in B stderr, got:\n%s", stderrB)
	}
	if !strings.Contains(stderrB, "waited ") {
		t.Errorf("expected waited duration in B stderr, got:\n%s", stderrB)
	}
}

func TestMultiWaiterSerializationAndCleanup(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	sentinel := filepath.Join(home, "active.sentinel")
	countLog := filepath.Join(home, "runs.log")

	const n = 4
	var wg sync.WaitGroup
	errs := make(chan error, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			script := `
if ! mkdir "$SENTINEL" 2>/dev/null; then
  echo "OVERLAP_DETECTED" >&2
  exit 99
fi
sleep 0.04
echo "$ID" >> "$COUNTLOG"
rmdir "$SENTINEL"
`
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "sh", "-c", script)
			cmd.Env = isolatedEnv(home,
				"SENTINEL="+sentinel,
				"COUNTLOG="+countLog,
				"ID="+strconv.Itoa(id),
			)
			out, err := cmd.CombinedOutput()
			if err != nil {
				errs <- fmt.Errorf("worker %d failed: %v\n%s", id, err, string(out))
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	data, err := os.ReadFile(countLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != n {
		t.Fatalf("expected %d runs, got %d: %q", n, len(lines), string(data))
	}

	stateDir := filepath.Join(home, ".local", "state", "oneatatime")
	if _, err := os.Stat(filepath.Join(stateDir, "holder")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected holder file removed after completion, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "lock")); err != nil {
		t.Errorf("expected lock file to remain on disk, stat err=%v", err)
	}
}

func TestNestedInvocationAndStaleOwnerPID(t *testing.T) {
	bin := testBinary(t)

	t.Run("nested_succeeds_without_deadlock", func(t *testing.T) {
		home := t.TempDir()
		// 3 levels deep: outer -> middle -> inner, bounded with timeout to catch deadlocks fast.
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c",
			`"$BIN" sh -c '"$BIN" sh -c "echo nested-3-ok"'`)
		cmd.Env = isolatedEnv(home, "BIN="+bin)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("nested invocation failed: %v\nstderr=%s", err, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "nested-3-ok" {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
	})

	t.Run("holder_write_failure_falls_back_unlocked_without_nested_deadlock", func(t *testing.T) {
		home := t.TempDir()
		holderDir := filepath.Join(home, ".local", "state", "oneatatime", "holder")
		if err := os.MkdirAll(holderDir, 0o700); err != nil {
			t.Fatal(err)
		}

		// Rename over a directory fails; wrapper must release flock and run unlocked
		// with ONEATATIME_OWNER_PID stripped so a nested invocation does not deadlock
		// or inherit a stale owner PID.
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c",
			`printf 'owner=[%s] ' "${ONEATATIME_OWNER_PID-unset}"; "$BIN" sh -c 'echo nested-after-holder-fail'`)
		cmd.Env = isolatedEnv(home, "BIN="+bin, ownerPIDEnv+"=12345")
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("nested run after holder failure failed/deadlocked: %v\nstderr=%s", err, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "owner=[unset] nested-after-holder-fail" {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "oneatatime: warning: running without lock:") {
			t.Errorf("expected unlocked fallback warning in stderr:\n%s", stderr.String())
		}
	})

	t.Run("stale_owner_pid_when_unlocked_still_acquires_lock", func(t *testing.T) {
		home := t.TempDir()
		holderPath := filepath.Join(home, ".local", "state", "oneatatime", "holder")
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `cat "$HOLDER"`)
		// Set stale owner PID to current test process PID (alive, but does NOT hold lock).
		cmd.Env = isolatedEnv(home,
			ownerPIDEnv+"="+strconv.Itoa(os.Getpid()),
			"HOLDER="+holderPath,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
		}
		// Holder file must exist during run and record the wrapper's own PID, not our stale PID.
		fields := strings.Fields(stdout.String())
		if len(fields) < 3 {
			t.Fatalf("expected valid holder content, got %q", stdout.String())
		}
		if fields[0] == strconv.Itoa(os.Getpid()) {
			t.Fatalf("expected wrapper to acquire lock under its own PID, got stale PID %s", fields[0])
		}
	})

	t.Run("stale_owner_pid_with_different_live_holder_does_not_bypass", func(t *testing.T) {
		home := t.TempDir()
		readyFile := filepath.Join(home, "holder.ready")
		releaseFile := filepath.Join(home, "holder.release")
		logFile := filepath.Join(home, "stale.log")

		cmdA := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
			`echo A_START >> "$LOG"; touch "$READY"; while [ ! -f "$RELEASE" ]; do sleep 0.01; done; echo A_END >> "$LOG"`)
		cmdA.Env = isolatedEnv(home, "READY="+readyFile, "RELEASE="+releaseFile, "LOG="+logFile)
		if err := cmdA.Start(); err != nil {
			t.Fatal(err)
		}
		waitForFile(t, readyFile, 5*time.Second)

		// B supplies a live PID (our test PID) that does NOT match holder A's PID.
		cmdB := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c", `echo B_START >> "$LOG"`)
		cmdB.Env = isolatedEnv(home,
			ownerPIDEnv+"="+strconv.Itoa(os.Getpid()),
			"LOG="+logFile,
		)
		var errB lockedBuffer
		cmdB.Stderr = &errB
		if err := cmdB.Start(); err != nil {
			touchFile(t, releaseFile)
			t.Fatal(err)
		}

		waitForOutput(t, &errB, "oneatatime: waiting for pid ", 5*time.Second)
		touchFile(t, releaseFile)

		if err := cmdA.Wait(); err != nil {
			t.Fatalf("cmdA failed: %v", err)
		}
		if err := cmdB.Wait(); err != nil {
			t.Fatalf("cmdB failed: %v\nstderr=%s", err, errB.String())
		}

		gotLog, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatal(err)
		}
		wantLog := "A_START\nA_END\nB_START\n"
		if string(gotLog) != wantLog {
			t.Fatalf("stale ONEATATIME_OWNER_PID bypassed lock!\ngot:\n%s\nwant:\n%s", string(gotLog), wantLog)
		}
	})
}

func TestSignalCancellationWhileWaiting(t *testing.T) {
	bin := testBinary(t)

	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			home := t.TempDir()
			readyFile := filepath.Join(home, "a.ready")
			holderPath := filepath.Join(home, ".local", "state", "oneatatime", "holder")

			cmdA := cmdWithTimeout(t, 10*time.Second, bin, "sh", "-c", `touch "$READY"; exec sleep 10`)
			cmdA.Env = isolatedEnv(home, "READY="+readyFile)
			if err := cmdA.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = cmdA.Process.Signal(syscall.SIGKILL)
				_ = cmdA.Wait()
			})
			waitForFile(t, readyFile, 5*time.Second)

			cmdB := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c", `echo SHOULD_NOT_RUN`)
			cmdB.Env = isolatedEnv(home)
			var errB lockedBuffer
			cmdB.Stderr = &errB
			if err := cmdB.Start(); err != nil {
				t.Fatal(err)
			}

			waitForOutput(t, &errB, "oneatatime: waiting for pid ", 5*time.Second)

			if err := cmdB.Process.Signal(sig); err != nil {
				t.Fatalf("failed to signal waiter: %v", err)
			}

			done := make(chan error, 1)
			go func() { done <- cmdB.Wait() }()

			select {
			case err := <-done:
				if err == nil {
					t.Fatalf("expected waiter to terminate on %s, got nil", sig)
				}
				ws, ok := cmdB.ProcessState.Sys().(syscall.WaitStatus)
				if !ok || !ws.Signaled() || ws.Signal() != sig {
					t.Fatalf("expected waiter killed by %s, got state=%v", sig, cmdB.ProcessState)
				}
			case <-time.After(3 * time.Second):
				_ = cmdB.Process.Kill()
				t.Fatalf("waiter hung after receiving %s", sig)
			}

			// Holder metadata for A must still be intact.
			if _, ok := readHolder(holderPath); !ok {
				t.Fatalf("canceled waiter corrupted or removed holder file")
			}
		})
	}
}

func TestSignalForwardingWhileRunning(t *testing.T) {
	bin := testBinary(t)

	selfBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name     string
		sig      syscall.Signal
		wantExit int
	}{
		{"SIGTERM", syscall.SIGTERM, 128 + int(syscall.SIGTERM)},
		{"SIGHUP", syscall.SIGHUP, 128 + int(syscall.SIGHUP)},
		{"non_tty_SIGINT", syscall.SIGINT, 128 + int(syscall.SIGINT)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			readyFile := filepath.Join(home, "child.ready")

			// Exec oneatatime via exec_default_sigs so SIGHUP/SIGINT/SIGTERM start at SIG_DFL
			// even when go test runs under a daemon/nohup harness with SIGHUP=SIG_IGN.
			cmd := cmdWithTimeout(t, 8*time.Second, selfBin, bin, "sh", "-c", `touch "$READY"; exec sleep 10`)
			cmd.Env = isolatedEnv(home, testHelperEnv+"=exec_default_sigs", "READY="+readyFile)
			cmd.Stdin = nil // /dev/null
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}

			waitForFile(t, readyFile, 5*time.Second)

			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatalf("failed to signal wrapper: %v", err)
			}

			err := cmd.Wait()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != tc.wantExit {
				t.Fatalf("expected exit %d, got err=%v stderr=%q", tc.wantExit, err, stderr.String())
			}
			wantDiag := fmt.Sprintf("oneatatime: exit %d — real ", tc.wantExit)
			if !strings.Contains(stderr.String(), wantDiag) {
				t.Errorf("expected %q in stderr, got:\n%s", wantDiag, stderr.String())
			}
		})
	}

	for _, tc := range []struct {
		name     string
		trapName string
		sig      syscall.Signal
	}{
		{"inherited_SIG_IGN_SIGHUP", "HUP", syscall.SIGHUP},
		{"inherited_SIG_IGN_SIGINT", "INT", syscall.SIGINT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			readyFile := filepath.Join(home, "ign.ready")
			releaseFile := filepath.Join(home, "ign.release")

			// Parent shell sets SIG_IGN via `trap "" <SIG>` and execs oneatatime so it inherits SIG_IGN.
			outerScript := fmt.Sprintf(
				`trap '' %s; exec "$BIN" sh -c 'touch "$READY"; while [ ! -f "$RELEASE" ]; do sleep 0.01; done; echo SURVIVED'`,
				tc.trapName,
			)
			cmd := cmdWithTimeout(t, 8*time.Second, "sh", "-c", outerScript)
			cmd.Env = isolatedEnv(home, "BIN="+bin, "READY="+readyFile, "RELEASE="+releaseFile)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}

			waitForFile(t, readyFile, 5*time.Second)

			if err := cmd.Process.Signal(tc.sig); err != nil {
				touchFile(t, releaseFile)
				t.Fatalf("failed to signal wrapper: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
			touchFile(t, releaseFile)

			if err := cmd.Wait(); err != nil {
				t.Fatalf("expected inherited SIG_IGN for %s to survive, got err=%v stderr=%s", tc.sig, err, stderr.String())
			}
			if strings.TrimSpace(stdout.String()) != "SURVIVED" {
				t.Fatalf("unexpected stdout: %q", stdout.String())
			}
		})
	}

	t.Run("pty_stdin_does_not_double_forward_SIGINT", func(t *testing.T) {
		ptmx, slave, err := openTestPTY()
		if err != nil {
			t.Skipf("could not open test PTY: %v", err)
		}
		defer ptmx.Close()
		defer slave.Close()

		home := t.TempDir()
		readyFile := filepath.Join(home, "pty.ready")
		releaseFile := filepath.Join(home, "pty.release")

		// Child traps SIGINT and counts deliveries. Sending SIGINT directly to the wrapper
		// with a PTY stdin must be caught by the wrapper and NOT forwarded to the child.
		cmd := cmdWithTimeout(t, 8*time.Second, selfBin, bin, "sh", "-c",
			`count=0; trap 'count=$((count+1))' INT; touch "$READY"; while [ ! -f "$RELEASE" ]; do sleep 0.01; done; echo "INT_COUNT=$count"`)
		cmd.Env = isolatedEnv(home, testHelperEnv+"=exec_default_sigs", "READY="+readyFile, "RELEASE="+releaseFile)
		cmd.Stdin = slave
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}

		waitForFile(t, readyFile, 5*time.Second)

		if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
			touchFile(t, releaseFile)
			t.Fatalf("failed to signal wrapper: %v", err)
		}
		time.Sleep(80 * time.Millisecond)
		touchFile(t, releaseFile)

		if err := cmd.Wait(); err != nil {
			t.Fatalf("expected wrapper with PTY stdin to catch SIGINT cleanly, got err=%v stderr=%s", err, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "INT_COUNT=0" {
			t.Fatalf("wrapper unexpectedly forwarded SIGINT when stdin is a PTY: stdout=%q stderr=%s", stdout.String(), stderr.String())
		}
	})

	t.Run("lock_held_until_signaled_child_exits", func(t *testing.T) {
		home := t.TempDir()
		readyFile := filepath.Join(home, "trap.ready")
		cleanedFile := filepath.Join(home, "trap.cleaned")
		waiterResult := filepath.Join(home, "waiter.saw")

		// Child traps SIGTERM, takes 200ms to clean up, then exits 42.
		cmdA := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
			`trap 'sleep 0.2; touch "$CLEANED"; exit 42' TERM; touch "$READY"; while :; do sleep 0.02; done`)
		cmdA.Env = isolatedEnv(home, "READY="+readyFile, "CLEANED="+cleanedFile)
		var errA bytes.Buffer
		cmdA.Stderr = &errA
		if err := cmdA.Start(); err != nil {
			t.Fatal(err)
		}
		waitForFile(t, readyFile, 5*time.Second)

		cmdB := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
			`if [ -f "$CLEANED" ]; then echo CLEANED_FIRST > "$RES"; else echo EARLY_LOCK > "$RES"; fi`)
		cmdB.Env = isolatedEnv(home, "CLEANED="+cleanedFile, "RES="+waiterResult)
		var errB lockedBuffer
		cmdB.Stderr = &errB
		if err := cmdB.Start(); err != nil {
			t.Fatal(err)
		}
		waitForOutput(t, &errB, "oneatatime: waiting for pid ", 5*time.Second)

		if err := cmdA.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}

		err := cmdA.Wait()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 {
			t.Fatalf("expected cmdA exit 42, got err=%v stderr=%s", err, errA.String())
		}
		if err := cmdB.Wait(); err != nil {
			t.Fatalf("cmdB failed: %v\nstderr=%s", err, errB.String())
		}

		got, err := os.ReadFile(waiterResult)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(got)) != "CLEANED_FIRST" {
			t.Fatalf("lock was released before signaled child exited: %q", string(got))
		}
	})
}

func TestExitCodesAndStartErrors(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()

	pathDir := t.TempDir()
	nonExecName := "oneatatime-nonexec-tool"
	nonExecPath := filepath.Join(pathDir, nonExecName)
	if err := os.WriteFile(nonExecPath, []byte("#!/bin/sh\necho hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testPath := pathDir + string(os.PathListSeparator) + os.Getenv("PATH")

	t.Run("nonzero_exit_preserved_with_timing", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", "exit 7")
		cmd.Env = isolatedEnv(home)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
			t.Fatalf("expected exit 7, got err=%v stderr=%s", err, stderr.String())
		}
		s := stderr.String()
		if !strings.Contains(s, "oneatatime: exit 7 — real ") ||
			!strings.Contains(s, " user ") || !strings.Contains(s, " sys ") {
			t.Errorf("missing timing summary in stderr:\n%s", s)
		}
	})

	t.Run("missing_command_exits_127", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "oneatatime-nonexistent-cmd-98765")
		cmd.Env = isolatedEnv(home)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 127 {
			t.Fatalf("expected exit 127, got err=%v stderr=%s", err, stderr.String())
		}
		if !strings.Contains(stderr.String(), "oneatatime: oneatatime-nonexistent-cmd-98765:") {
			t.Errorf("expected command name in error output:\n%s", stderr.String())
		}
	})

	t.Run("non_executable_abs_path_exits_126", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, nonExecPath)
		cmd.Env = isolatedEnv(home)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 126 {
			t.Fatalf("expected exit 126, got err=%v stderr=%s", err, stderr.String())
		}
		if !strings.Contains(stderr.String(), "oneatatime: "+nonExecPath+":") {
			t.Errorf("expected path in error output:\n%s", stderr.String())
		}
	})

	t.Run("non_executable_path_basename_exits_126", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, nonExecName)
		cmd.Env = isolatedEnv(home, "PATH="+testPath)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 126 {
			t.Fatalf("expected exit 126 for non-executable on PATH, got err=%v stderr=%s", err, stderr.String())
		}
		if !strings.Contains(stderr.String(), "oneatatime: "+nonExecName+":") {
			t.Errorf("expected command name in error output:\n%s", stderr.String())
		}
	})

	t.Run("nested_non_executable_abs_path_exits_126", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `"$BIN" "$TARGET"`)
		cmd.Env = isolatedEnv(home, "BIN="+bin, "TARGET="+nonExecPath)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 126 {
			t.Fatalf("expected nested exit 126 for abs path, got err=%v stderr=%s", err, stderr.String())
		}
	})

	t.Run("nested_non_executable_path_basename_exits_126", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `"$BIN" "$TARGET"`)
		cmd.Env = isolatedEnv(home, "BIN="+bin, "TARGET="+nonExecName, "PATH="+testPath)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 126 {
			t.Fatalf("expected nested exit 126 for PATH basename, got err=%v stderr=%s", err, stderr.String())
		}
	})

	t.Run("nested_missing_command_exits_127", func(t *testing.T) {
		cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `"$BIN" oneatatime-nonexistent-cmd-98765`)
		cmd.Env = isolatedEnv(home, "BIN="+bin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 127 {
			t.Fatalf("expected nested exit 127 for missing command, got err=%v stderr=%s", err, stderr.String())
		}
	})
}

func TestTimingAccuracyWithCPUGrandchild(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	selfBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Grandchild runs our own test binary in cpuburn mode for >= 200ms of pure user CPU,
	// reaped by sh so wait4/rusage reports it in ProcessState.UserTime().
	cmd := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c", `"$SELF"`)
	cmd.Env = isolatedEnv(home, "SELF="+selfBin, testHelperEnv+"=cpuburn")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("cpu grandchild test failed: %v\nstderr=%s", err, stderr.String())
	}

	re := regexp.MustCompile(`oneatatime: exit 0 — real (\d+\.\d+)s user (\d+\.\d+)s sys (\d+\.\d+)s`)
	m := re.FindStringSubmatch(stderr.String())
	if m == nil {
		t.Fatalf("timing summary did not match expected format:\n%s", stderr.String())
	}
	realSec, _ := strconv.ParseFloat(m[1], 64)
	userSec, _ := strconv.ParseFloat(m[2], 64)
	if realSec < 0.1 {
		t.Errorf("expected real time >= 0.1s, got %.1fs (stderr: %s)", realSec, stderr.String())
	}
	if userSec < 0.1 {
		t.Errorf("expected user time >= 0.1s from reaped grandchild, got %.1fs (stderr: %s)", userSec, stderr.String())
	}
}

func TestBrokenStderrPipeSIGPIPE(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	readyFile := filepath.Join(home, "sigpipe.ready")
	releaseFile := filepath.Join(home, "sigpipe.release")
	doneFile := filepath.Join(home, "sigpipe.done")
	waiterSaw := filepath.Join(home, "waiter.saw")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Close read end BEFORE starting so every diagnostic write hits EPIPE / SIGPIPE.
	_ = r.Close()

	cmdA := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
		`touch "$READY"; while [ ! -f "$RELEASE" ]; do sleep 0.01; done; touch "$DONE"`)
	cmdA.Env = isolatedEnv(home, "READY="+readyFile, "RELEASE="+releaseFile, "DONE="+doneFile)
	cmdA.Stderr = w
	if err := cmdA.Start(); err != nil {
		_ = w.Close()
		t.Fatal(err)
	}
	_ = w.Close()

	waitForFile(t, readyFile, 5*time.Second)

	// Start a waiter to prove A kept holding the lock all the way until DONE was created.
	cmdB := cmdWithTimeout(t, 8*time.Second, bin, "sh", "-c",
		`if [ -f "$DONE" ]; then echo HELD_FULL_TIME > "$SAW"; else echo DROPPED_EARLY > "$SAW"; fi`)
	cmdB.Env = isolatedEnv(home, "DONE="+doneFile, "SAW="+waiterSaw)
	var errB lockedBuffer
	cmdB.Stderr = &errB
	if err := cmdB.Start(); err != nil {
		touchFile(t, releaseFile)
		t.Fatal(err)
	}

	waitForOutput(t, &errB, "oneatatime: waiting for pid ", 5*time.Second)
	touchFile(t, releaseFile)

	if err := cmdA.Wait(); err != nil {
		t.Fatalf("cmdA died under broken stderr pipe (SIGPIPE): %v", err)
	}
	if err := cmdB.Wait(); err != nil {
		t.Fatalf("cmdB failed: %v\n%s", err, errB.String())
	}

	got, err := os.ReadFile(waiterSaw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "HELD_FULL_TIME" {
		t.Fatalf("lock dropped early under SIGPIPE: %q", string(got))
	}
}

func TestCloexecNoLockInheritanceByGrandchild(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	pidFile := filepath.Join(home, "grandchild.pid")

	// Spawn a background grandchild that does NOT close extra FDs >= 3, then exit immediately.
	cmdA := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c",
		`sleep 5 </dev/null >/dev/null 2>&1 & echo $! > "$PIDFILE"`)
	cmdA.Env = isolatedEnv(home, "PIDFILE="+pidFile)
	var errA bytes.Buffer
	cmdA.Stderr = &errA
	if err := cmdA.Run(); err != nil {
		t.Fatalf("cmdA failed: %v\n%s", err, errA.String())
	}

	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	gcPID, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || gcPID <= 0 {
		t.Fatalf("invalid grandchild pid: %q", string(pidBytes))
	}
	t.Cleanup(func() {
		_ = syscall.Kill(gcPID, syscall.SIGKILL)
	})

	if !pidAlive(gcPID) {
		t.Fatalf("expected grandchild pid %d to still be alive", gcPID)
	}

	// Next waiter must acquire the lock immediately, not block 5s on the grandchild.
	start := time.Now()
	cmdB := cmdWithTimeout(t, 3*time.Second, bin, "true")
	cmdB.Env = isolatedEnv(home)
	var errB bytes.Buffer
	cmdB.Stderr = &errB
	if err := cmdB.Run(); err != nil {
		t.Fatalf("cmdB failed: %v\n%s", err, errB.String())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cmdB waited %v — grandchild likely inherited lock FD!", elapsed)
	}
	if strings.Contains(errB.String(), "waiting for") {
		t.Errorf("cmdB should not have waited while only grandchild was alive:\n%s", errB.String())
	}
}

func TestIsTTY(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	if isTTY(devNull.Fd()) {
		t.Errorf("expected isTTY(/dev/null) == false")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if isTTY(r.Fd()) || isTTY(w.Fd()) {
		t.Errorf("expected isTTY(pipe) == false")
	}

	ptmx, slave, err := openTestPTY()
	if err != nil {
		t.Skipf("could not open test PTY: %v", err)
	}
	defer ptmx.Close()
	defer slave.Close()

	if !isTTY(slave.Fd()) {
		t.Errorf("expected isTTY(pty slave) == true")
	}
}

func openTestPTY() (master, slave *os.File, err error) {
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = ptmx.Close()
		}
	}()

	switch runtime.GOOS {
	case "darwin":
		const (
			ioctlTIOCPTYGRANT = 0x20007454
			ioctlTIOCPTYUNLK  = 0x20007452
			ioctlTIOCPTYGNAME = 0x40807453
		)
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCPTYGRANT, 0); errno != 0 {
			return nil, nil, errno
		}
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCPTYUNLK, 0); errno != 0 {
			return nil, nil, errno
		}
		var buf [128]byte
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCPTYGNAME, uintptr(unsafe.Pointer(&buf[0]))); errno != 0 {
			return nil, nil, errno
		}
		n := bytes.IndexByte(buf[:], 0)
		if n < 0 {
			n = len(buf)
		}
		slaveName := string(buf[:n])
		slaveFile, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
		if err != nil {
			return nil, nil, err
		}
		cleanup = false
		return ptmx, slaveFile, nil

	case "linux":
		const (
			ioctlTIOCSPTLCK = 0x40045431
			ioctlTIOCGPTN   = 0x80045430
		)
		var unlock int32
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
			return nil, nil, errno
		}
		var ptn uint32
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCGPTN, uintptr(unsafe.Pointer(&ptn))); errno != 0 {
			return nil, nil, errno
		}
		slaveName := fmt.Sprintf("/dev/pts/%d", ptn)
		slaveFile, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
		if err != nil {
			return nil, nil, err
		}
		cleanup = false
		return ptmx, slaveFile, nil

	default:
		return nil, nil, fmt.Errorf("unsupported GOOS %s", runtime.GOOS)
	}
}

func TestLabelRedaction(t *testing.T) {
	bin := testBinary(t)
	home := t.TempDir()
	workDir := filepath.Join(t.TempDir(), "back44", "uitests")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	holderPath := filepath.Join(home, ".local", "state", "oneatatime", "holder")

	cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `cat "$HOLDER"`, "_", "--token=SECRET123", "password=TOPSECRET")
	cmd.Dir = workDir
	cmd.Env = isolatedEnv(home, "HOLDER="+holderPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("command failed: %v\nstderr=%s", err, stderr.String())
	}

	holderContent := stdout.String()
	stderrContent := stderr.String()

	for _, secret := range []string{"SECRET123", "TOPSECRET", "--token"} {
		if strings.Contains(holderContent, secret) {
			t.Errorf("secret %q leaked into holder file: %q", secret, holderContent)
		}
		if strings.Contains(stderrContent, secret) {
			t.Errorf("secret %q leaked into stderr: %q", secret, stderrContent)
		}
	}

	wantLabel := "back44/uitests · sh"
	if !strings.Contains(holderContent, wantLabel) {
		t.Errorf("expected %q in holder file, got %q", wantLabel, holderContent)
	}
	if !strings.Contains(stderrContent, "oneatatime: running "+wantLabel) {
		t.Errorf("expected running line with %q in stderr, got:\n%s", wantLabel, stderrContent)
	}
}

func TestHeartbeatDuringWait(t *testing.T) {
	home := t.TempDir()
	lockDir := filepath.Join(home, ".local", "state", "oneatatime")
	lockPath := filepath.Join(lockDir, "lock")
	holderPath := filepath.Join(lockDir, "holder")

	holderLock, err := openLockFile(lockDir, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer holderLock.Close()
	if err := flockRetry(int(holderLock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if err := writeHolder(lockDir, holderPath, 424242, time.Now().Add(-5*time.Second).Unix(), "proj/app · go"); err != nil {
		t.Fatal(err)
	}

	waiterLock, err := openLockFile(lockDir, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer waiterLock.Close()

	var diagBuf lockedBuffer
	prevDiag := diagOut
	prevInterval := heartbeatInterval
	diagOut = &diagBuf
	heartbeatInterval = 30 * time.Millisecond
	t.Cleanup(func() {
		diagOut = prevDiag
		heartbeatInterval = prevInterval
	})

	// Release lock deterministically once the heartbeat line is actually observed.
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(diagBuf.String(), "oneatatime: still waiting (") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = holderLock.Close()
	}()

	locked, waited, nested, err := acquireLock(waiterLock, holderPath)
	if err != nil || !locked || nested {
		t.Fatalf("unexpected acquireLock result: locked=%v nested=%v err=%v", locked, nested, err)
	}
	if waited <= 0 {
		t.Errorf("expected positive waited duration, got %v", waited)
	}

	out := diagBuf.String()
	if !strings.Contains(out, "oneatatime: waiting for pid 424242 (") {
		t.Errorf("missing initial waiting message:\n%s", out)
	}
	if !strings.Contains(out, "oneatatime: still waiting (") {
		t.Errorf("missing heartbeat message:\n%s", out)
	}
	if !strings.Contains(out, "proj/app · go") {
		t.Errorf("missing holder label in heartbeat:\n%s", out)
	}
}

func TestFallbackWhenLockDirUnwritable(t *testing.T) {
	bin := testBinary(t)
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := cmdWithTimeout(t, 5*time.Second, bin, "sh", "-c", `printf 'owner=[%s] ran-anyway\n' "${ONEATATIME_OWNER_PID-unset}"`)
	cmd.Env = isolatedEnv(blocker, ownerPIDEnv+"=12345")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("expected fallback run to succeed, got err=%v stderr=%s", err, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "owner=[unset] ran-anyway" {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "oneatatime: warning: running without lock:") {
		t.Errorf("expected fallback warning in stderr, got:\n%s", stderr.String())
	}
}

func TestFormatSpanAndLabel(t *testing.T) {
	spanCases := []struct {
		d    time.Duration
		want string
	}{
		{-2 * time.Second, "0.0s"},
		{0, "0.0s"},
		{12340 * time.Millisecond, "12.3s"},
		{59960 * time.Millisecond, "1m00.0s"},
		{2*time.Minute + 4300*time.Millisecond, "2m04.3s"},
		{time.Hour + 2*time.Minute + 4300*time.Millisecond, "1h02m04.3s"},
	}
	for _, tc := range spanCases {
		if got := formatSpan(tc.d); got != tc.want {
			t.Errorf("formatSpan(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}

	labelCases := []struct {
		cwd  string
		prog string
		want string
	}{
		{"/Users/andreyvit/Developer/back44/uitests", "npm", "back44/uitests · npm"},
		{"/tmp", "go", "tmp · go"},
		{"/", "sh", "/ · sh"},
	}
	for _, tc := range labelCases {
		if got := formatLabel(tc.cwd, tc.prog); got != tc.want {
			t.Errorf("formatLabel(%q, %q) = %q, want %q", tc.cwd, tc.prog, got, tc.want)
		}
	}
}
