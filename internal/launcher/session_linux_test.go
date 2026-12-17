package launcher

import "syscall"

// sessionID returns the session of the calling process; the syscall
// package of Linux has no Getsid.
func sessionID() int {
	sid, _, _ := syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)
	return int(sid)
}
