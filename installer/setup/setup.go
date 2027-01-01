// Package setup implements the idempotent Camp onboarding flow: prepare
// configuration and data, establish the local user and starter workspace,
// register an agent, save its credential privately, and install selected
// clients. Rerunning reuses identities, workspaces, and choices; a failure
// at any stage resumes safely on the next run.
package setup

import (
	"context"

	"fmt"
	"os"

	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

// Registration is what a register operation returns (local or remote).
type Registration struct {
	UserID    string `json:"user_id"`
	AgentID   string `json:"agent_id"`
	Token     string `json:"token"`
	Workspace string `json:"workspace"`
}

// Registerer registers an agent on a server; production uses the HTTP
// endpoint, tests inject a fake.
type Registerer interface {
	Register(ctx context.Context, server, name, clientLabel, existingToken string) (Registration, error)
	Verify(ctx context.Context, server, token string) error
}

// ClientInstaller installs one client integration; production uses
// clientconfig.Install, tests inject a fake that can fail on demand.
type ClientInstaller interface {
	Install(client, profile string) error
}

// RuntimePaths are the absolute Python/adapter/Monty locations a local
// server should use (from a runtime pack or a development checkout).
type RuntimePaths struct {
	Python, Script, Monty string
}

// RuntimeAcquirer supplies the matched server runtime for local setup.
// Production downloads a verified pack; tests inject a fake.
type RuntimeAcquirer interface {
	Acquire(ctx context.Context, version string) (RuntimePaths, error)
}

// Options configure one setup run.
type Options struct {
	// ConfigPath is the persistent configuration file (empty: user default).
	ConfigPath string
	Profile    string
	// Server is an existing remote server; empty means local instance.
	Server string
	// AgentName is the display name for this machine's agent.
	AgentName string
	// Clients lists client keys to integrate (claude-code, codex, ...).
	Clients []string
	// Local marks a local-instance run (setup prepares the runtime and
	// the instance bootstrap); remote runs skip both.
	Local    bool
	Launcher string

	// Registerer and Installer are injectable seams.
	Registerer      Registerer
	ClientInstaller ClientInstaller
}

// Result summarizes the run.
type Result struct {
	Profile   string   `json:"profile"`
	Server    string   `json:"server"`
	Workspace string   `json:"workspace"`
	UserID    string   `json:"user_id"`
	AgentID   string   `json:"agent_id"`
	Clients   []string `json:"clients"`
	Pending   []string `json:"pending,omitempty"`
}

// AcquireRuntime obtains the matched server runtime and persists its
// paths into the configuration, so the server finds a working runner on
// its first start. Callers run this before bootstrapping or starting the
// local service. A failed acquisition aborts setup: an instance whose
// runner cannot start is not a working installation. A nil acquirer is a
// no-op (development checkouts supply their own runner).
func AcquireRuntime(ctx context.Context, acquirer RuntimeAcquirer, version, configPath string) error {
	if acquirer == nil {
		return nil
	}
	if _, err := LoadForLocalSave(configPath); err != nil {
		return err
	}
	paths, err := acquirer.Acquire(ctx, version)
	if err != nil {
		return fmt.Errorf("acquire server runtime: %w (previous installation, if any, is untouched)", err)
	}
	cfg, err := LoadForLocalSave(configPath)
	if err != nil {
		return err
	}
	cfg.RunnerPython, cfg.RunnerScript, cfg.RunnerMonty = paths.Python, paths.Script, paths.Monty
	return config.Save(configPath, cfg)
}

// Run performs setup. It is idempotent: existing identities and client
// entries are reused, never duplicated. Concurrent runs are serialized by
// a setup lock in private profile storage, so parallel invocations cannot
// register duplicate identities.
func Run(ctx context.Context, o Options) (Result, error) {
	if o.ConfigPath == "" {
		o.ConfigPath = config.UserPath()
	}
	server := o.Server
	admin := ""
	if server == "" || o.Local {
		cfg, err := config.Load(o.ConfigPath, config.Overrides{})
		if err != nil {
			return Result{}, err
		}
		if server == "" {
			server = "http://" + cfg.Listen
		}
		if o.Local {
			admin, _ = (credstore.Store{Dir: credstore.DefaultDir()}).Load(credstore.ServerAdminRef(cfg))
		}
	}
	transport, ok := o.Registerer.(connection.Transport)
	if !ok {
		return Result{}, fmt.Errorf("registration adapter does not support retry-safe connections")
	}
	profile, err := connection.Connect(ctx, connection.Options{Server: server, Profile: o.Profile, Local: o.Local, Launcher: o.Launcher, AgentName: o.AgentName, AdmissionToken: admin, Transport: transport})
	if err != nil {
		return Result{}, err
	}
	result := Result{Server: profile.ServerURL, Profile: profile.Name, UserID: profile.UserID, AgentID: profile.AgentID, Workspace: profile.Workspace}
	if batch, ok := o.ClientInstaller.(interface {
		InstallBatch([]string, profiles.Profile) ([]string, error)
	}); ok {
		result.Clients, err = batch.InstallBatch(o.Clients, profile)
		if err != nil {
			result.Pending = append(result.Pending, o.Clients[len(result.Clients):]...)
		}
		return result, err
	}
	for i, client := range o.Clients {
		if err = o.ClientInstaller.Install(client, profile.Name); err != nil {
			result.Pending = append(result.Pending, o.Clients[i:]...)
			return result, fmt.Errorf("install client %s: %w (rerun camp setup to resume)", client, err)
		}
		result.Clients = append(result.Clients, client)
	}
	return result, nil
}

// NormalizeServer preserves endpoint boundaries while ignoring a trailing slash.
func NormalizeServer(server string) (string, error) {
	return connection.NormalizeServer(server)
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func defaultAgentName() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "camp-agent"
	}
	return agentNameForHost(host)
}

// Hostnames can exceed the registration API's 64-byte display-name limit.
func agentNameForHost(host string) string {
	if len(host) > 64 {
		host = host[:64]
	}
	return host
}
