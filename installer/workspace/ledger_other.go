//go:build !linux && !darwin

package workspace

import "os"

func lockLedger(*os.File) error { return ErrInvalid }
func unlockLedger(*os.File)     {}
