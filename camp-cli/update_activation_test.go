package campcli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseActivationLocksSharedInstallation(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "active-release")
	if err := os.WriteFile(marker, []byte("1.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	entered, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- activateRelease(dir, "v2.0.0", "v1.0.0", func() error {
			close(entered)
			<-finish
			return nil
		})
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first update failed before migrating: %v", err)
	}

	called := false
	migrate := func() error { called = true; return nil }
	err := activateRelease(dir, "v3.0.0", "v1.0.0", migrate)
	close(finish)
	if first := <-done; first != nil {
		t.Fatal(first)
	}
	if err == nil || called {
		t.Fatalf("second update entered migration while lock was held, error = %v", err)
	}
	if err := activateRelease(dir, "v3.0.0", "v1.0.0", migrate); err != nil || !called {
		t.Fatalf("retry failed: %v", err)
	}
	called = false
	if err := activateRelease(dir, "v2.0.0", "v1.0.0", migrate); err == nil || called {
		t.Fatalf("downgrade reached migration, error = %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "3.0.0\n" {
		t.Fatalf("active release = %q, error = %v", data, err)
	}
}

func TestReleaseActivationLeavesMarkerOnMigrationFailure(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "active-release")
	if err := os.WriteFile(marker, []byte("1.0.0-rc.2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("migration failed")
	if err := activateRelease(dir, "v1.0.0-rc.10", "v1.0.0-rc.2", func() error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("wrong error: %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || strings.TrimSpace(string(data)) != "1.0.0-rc.2" {
		t.Fatalf("active release = %q, error = %v", data, err)
	}
}
