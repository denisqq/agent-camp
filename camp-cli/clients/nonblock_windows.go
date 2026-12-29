//go:build windows

package clients

import "os"

// openNonBlocking opens path for reading; Windows has no FIFO race, and the
// caller still verifies the descriptor's type before reading.
func openNonBlocking(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY, 0)
}
