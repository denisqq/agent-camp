package campserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/objectstore"
	"github.com/denisqq/agent-camp/camp-server/runtime"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func bootstrapAdmin(ctx context.Context, engine *server.Engine) error {
	store := credstore.Store{Dir: credstore.DefaultDir()}
	if err := os.MkdirAll(store.Dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(store.Dir, "server-setup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	if objects, ok := engine.Store.Objects.(*objectstore.S3); ok {
		if err := objects.EnsureBucket(ctx); err != nil {
			return err
		}
	}
	token, err := store.Load("server-admin")
	if errors.Is(err, os.ErrNotExist) {
		if _, err := engine.Store.Load(ctx, "shared"); !errors.Is(err, camp.ErrNotFound) {
			if err != nil {
				return err
			}
			return fmt.Errorf("restore the local server-admin credential for the existing instance")
		}
		token = makeToken()
		// Save before bootstrap so a partial setup can resume with one identity.
		if err := store.Save("server-admin", token); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err := engine.Store.Load(ctx, "shared"); err == nil {
		if _, err := engine.Auth.Authenticate(ctx, token); err != nil {
			return fmt.Errorf("stored server-admin credential does not authenticate to this instance: %w", err)
		}
	} else if !errors.Is(err, camp.ErrNotFound) {
		return err
	}
	return engine.Bootstrap(ctx, token, true)
}
