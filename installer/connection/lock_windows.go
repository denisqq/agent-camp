//go:build windows

package connection

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// Windows artifacts are not published. Fail safely on a concurrent writer.
func lock(ctx context.Context, dir string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "connection.lock")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("another Camp connection holds %s", path)
	}
	return func() { file.Close(); os.Remove(path) }, nil
}
