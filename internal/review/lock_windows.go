//go:build windows

package review

import (
	"os"
	"syscall"
	"unsafe"
)

// LockFileEx and UnlockFileEx from kernel32, loaded through the standard library so that the
// Windows build needs no module beyond it.
var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 0x2

// lockFile takes a LockFileEx lock on the whole of path (shared for readers, exclusive for
// writers), the Windows counterpart of flock: it blocks until granted and is released when the
// file is unlocked or closed, also across processes.
func lockFile(path string, exclusive bool) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		return nil, err
	}
	var flags uintptr
	if exclusive {
		flags = lockfileExclusiveLock
	}
	ol := new(syscall.Overlapped)
	h := uintptr(f.Fd())
	if r, _, e := procLockFileEx.Call(h, flags, 0, 0xFFFFFFFF, 0xFFFFFFFF, uintptr(unsafe.Pointer(ol))); r == 0 {
		f.Close()
		return nil, &os.PathError{Op: "LockFileEx", Path: path, Err: e}
	}
	return func() {
		procUnlockFileEx.Call(h, 0, 0xFFFFFFFF, 0xFFFFFFFF, uintptr(unsafe.Pointer(ol)))
		f.Close()
	}, nil
}
