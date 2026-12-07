package campcli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var releaseVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)
var releaseNumber = regexp.MustCompile(`^[0-9]+$`)

func activateRelease(dir, version, source string, migrate func() error) error {
	candidate := releaseVersion.FindStringSubmatch(version)
	if candidate == nil {
		return fmt.Errorf("invalid Camp release version %q", version)
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".update.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	// Hold the installation lock in the process that migrates and publishes.
	// Different server configs can still share this installation.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("lock Camp installation for update: %w", err)
	}

	marker := filepath.Join(dir, "active-release")
	raw, err := os.ReadFile(marker)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	active := strings.TrimSpace(string(raw))
	for _, current := range []string{active, source} {
		if parsed := releaseVersion.FindStringSubmatch(current); parsed != nil && compareReleases(candidate, parsed) < 0 {
			return fmt.Errorf("activation would downgrade Camp from %s to %s", current, version)
		}
	}
	temp, err := os.CreateTemp(dir, ".activate-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := fmt.Fprintln(temp, strings.TrimPrefix(version, "v"))
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	if err := migrate(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), marker)
}

func compareReleases(a, b []string) int {
	for i := 1; i <= 3; i++ {
		if order := compareReleaseNumbers(a[i], b[i]); order != 0 {
			return order
		}
	}
	switch {
	case a[4] == b[4]:
		return 0
	case a[4] == "":
		return 1
	case b[4] == "":
		return -1
	}
	left, right := strings.Split(a[4], "."), strings.Split(b[4], ".")
	for i := 0; i < min(len(left), len(right)); i++ {
		x, y := left[i], right[i]
		numericX, numericY := releaseNumber.MatchString(x), releaseNumber.MatchString(y)
		var order int
		switch {
		case numericX && numericY:
			order = compareReleaseNumbers(x, y)
		case numericX:
			order = -1
		case numericY:
			order = 1
		default:
			order = strings.Compare(x, y)
		}
		if order != 0 {
			return order
		}
	}
	return cmp.Compare(len(left), len(right))
}

func compareReleaseNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if order := cmp.Compare(len(a), len(b)); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}
