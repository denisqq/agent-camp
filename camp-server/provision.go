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

func bootstrapAdmin(ctx context.Context, engine *server.Engine, ref string) error {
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
	_, err = engine.Store.Load(ctx, "shared")
	if err != nil && !errors.Is(err, camp.ErrNotFound) {
		return err
	}
	existing := err == nil
	token, err := store.Load(ref)
	switch {
	case err == nil:
		if existing && !bootstrapCredential(ctx, engine, token) {
			return fmt.Errorf("stored administrator credential %s does not authenticate to this instance", ref)
		}
	case errors.Is(err, os.ErrNotExist):
		// Previous versions used one credential file for every configuration.
		// Only import its token when this control database already trusts it.
		legacy, legacyErr := store.Load("server-admin")
		if legacyErr == nil && bootstrapCredential(ctx, engine, legacy) {
			token = legacy
		} else if existing {
			return fmt.Errorf("restore the local administrator credential %s for the existing instance", ref)
		} else {
			token = makeToken()
		}
		// Save before bootstrap so a partial setup can resume with one identity.
		if err := store.Save(ref, token); err != nil {
			return err
		}
	default:
		return err
	}
	return engine.Bootstrap(ctx, token, true)
}

func bootstrapCredential(ctx context.Context, engine *server.Engine, token string) bool {
	principal, err := engine.Auth.Authenticate(ctx, token)
	return err == nil && principal.Role == "admin" && principal.Subject == "system" && principal.ParentHash == ""
}
