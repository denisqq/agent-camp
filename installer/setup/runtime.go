package setup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/denisqq/agent-camp/installer/runtimepack"
	"github.com/denisqq/agent-camp/internal/buildinfo"
	"github.com/denisqq/agent-camp/internal/config"
)

func runtimeConfig(path string) (config.Config, error) {
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		return config.Config{}, err
	}
	return cfg, cfg.CheckSQLitePaths(false)
}

// PrepareLocalRuntime is shared by server-only setup and the combined wizard.
func PrepareLocalRuntime(ctx context.Context, path string) error {
	if _, err := runtimeConfig(path); err != nil {
		return err
	}
	if err := ensureLocalConfig(path); err != nil {
		return err
	}
	cfg, err := runtimeConfig(path)
	if err != nil {
		return err
	}
	if os.Getenv("CAMP_RUNTIME_VERSION") == "" && !managedRuntime(cfg.RunnerScript) &&
		executableFile(cfg.RunnerPython) && executableFile(cfg.RunnerMonty) && regularFile(cfg.RunnerScript) {
		return config.Save(path, cfg)
	}
	version := env("CAMP_RUNTIME_VERSION", buildinfo.Version)
	var acquirer RuntimeAcquirer = packRuntime{base: env("CAMP_RUNTIME_BASE", runtimepack.DefaultBaseURL)}
	if version == "dev" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		acquirer = developmentRuntime{root: cwd}
	}
	return AcquireRuntime(ctx, acquirer, version, path)
}

// A managed adapter is stored in the versioned runtime cache. Custom
// adapters outside this layout remain under the operator's control.
func managedRuntime(script string) bool {
	root := filepath.Dir(filepath.Dir(filepath.Dir(script)))
	return strings.HasPrefix(filepath.Base(root), "runtime-") &&
		filepath.Base(filepath.Dir(root)) == "runtimes" &&
		script == filepath.Join(root, "runtime", "adapter", "camp_runner.py")
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
func executableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}
func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

type developmentRuntime struct{ root string }

func (p developmentRuntime) Acquire(context.Context, string) (RuntimePaths, error) {
	paths := RuntimePaths{Python: env("CAMP_RUNNER_PYTHON", filepath.Join(p.root, "runner/.venv/bin/python")), Script: env("CAMP_RUNNER_SCRIPT", filepath.Join(p.root, "runner/camp_runner.py")), Monty: env("CAMP_MONTY_BINARY", filepath.Join(p.root, "runner/.venv/bin/monty"))}
	for _, path := range []string{paths.Python, paths.Script, paths.Monty} {
		if !filepath.IsAbs(path) {
			return RuntimePaths{}, fmt.Errorf("runner path must be absolute: %s", path)
		}
		if _, err := os.Stat(path); err != nil {
			return RuntimePaths{}, err
		}
	}
	return paths, nil
}

// packRuntime downloads verified runtime packs from the release base.
type packRuntime struct{ base string }

func (p packRuntime) Acquire(ctx context.Context, version string) (RuntimePaths, error) {
	m := runtimepack.Manager{BaseURL: p.base, CacheDir: runtimepack.DefaultCacheDir()}
	paths, err := m.Ensure(ctx, version, runtimepack.Platform(runtime.GOOS, runtime.GOARCH))
	if err != nil {
		return RuntimePaths{}, err
	}
	return RuntimePaths{Python: paths.Python, Script: paths.Script, Monty: paths.Monty}, nil
}

// ensureLocalConfig writes the default configuration when none exists,
// mirroring setup.Run's first stage so bootstrap and serve see the same
// file.
func ensureLocalConfig(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	cfg := config.Defaults(filepath.Join(filepath.Dir(path), "camp-data"))
	cfg.Registration.StarterWorkspace = "workspace"
	return config.Save(path, cfg)
}
