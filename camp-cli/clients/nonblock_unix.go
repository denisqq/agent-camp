//go:build !windows

package clients

import (
	"os"
	"syscall"
)

// openNonBlocking opens path for reading without blocking should a FIFO have
// replaced a regular file between Lstat and open; the caller still verifies
// the descriptor's type before reading.
func openNonBlocking(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
