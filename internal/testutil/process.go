//go:build unix

package testutil

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Running reports whether pid is a live process. Zombies count as
// terminated: in containers whose PID 1 does not reap orphans, such as
// GitHub Actions job containers, a killed grandchild stays a zombie
// indefinitely.
func Running(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return true // no procfs, for example on macOS
	}
	// The state follows the command name, which is enclosed in parentheses.
	if i := strings.LastIndexByte(string(stat), ')'); i >= 0 && i+2 < len(stat) {
		return stat[i+2] != 'Z'
	}
	return true
}

// Gone reports whether pid stops running within d.
func Gone(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for Running(pid) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// ReadPID waits until the file path holds a process ID, as written by a
// script with echo $! or echo $$, and returns it.
func ReadPID(t testing.TB, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(path)
		if s := strings.TrimSpace(string(data)); strings.HasSuffix(string(data), "\n") {
			pid, err := strconv.Atoi(s)
			if err != nil {
				t.Fatalf("%s holds %q, not a process ID", path, data)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("no process ID in %s", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
