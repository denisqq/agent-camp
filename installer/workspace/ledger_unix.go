//go:build linux || darwin

package workspace

import (
	"os"
	"syscall"
)

func lockLedger(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
func unlockLedger(f *os.File)     { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
