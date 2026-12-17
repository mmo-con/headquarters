//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package launcher

import "syscall"

// sessionID returns the session of the calling process.
func sessionID() int {
	sid, _ := syscall.Getsid(0)
	return sid
}
