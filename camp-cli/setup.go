package campcli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/localservice"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/runtimepack"
	"github.com/denisqq/agent-camp/installer/setup"
	"github.com/denisqq/agent-camp/internal/buildinfo"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/spf13/cobra"
)

// setupCmd is the one-command onboarding path. Default mode prepares a
// local instance, starts camp-server, and integrates the selected agent
// clients. Flags make it fully noninteractive for agent-driven installs;
// `setup storage` and `setup agents` revisit one section.
func setupCmd() *cobra.Command {
	var database string
	var profileName string
	var inviteStdin bool
	var databaseStdin bool
	c := &cobra.Command{
		Use:   "setup",
		Short: "Prepare Camp and connect agent clients",
		Long: "One-command onboarding: configuration, local identity, starter\n" +
			"workspace, a running local camp-server, and client integrations.\n" +
			"Rerunning reuses identities and choices; a failure resumes safely.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if setupWantsWizard(cmd, setupTerminal(cmd.InOrStdin(), cmd.OutOrStdout())) {
				return interactiveSetup(cmd)
			}
			explicitInteractive, _ := cmd.Flags().GetBool("interactive")
			if explicitInteractive {
				return fmt.Errorf("--interactive requires a terminal and cannot be combined with --json, --non-interactive, --database-url-stdin, --invite-stdin or --profile")
			}
			serverAddr, _ := cmd.Flags().GetString("server")
			name, _ := cmd.Flags().GetString("name")
			clients, _ := cmd.Flags().GetString("clients")
			jsonOut, _ := cmd.Flags().GetBool("json")
			startService, _ := cmd.Flags().GetBool("service")

			clientList := splitClients(clients)
			for _, c := range clientList {
				if !knownClient(c) {
					return fmt.Errorf("unknown client %q (supported: %s)", c, supportedClientNames())
				}
			}
			if serverAddr == "" && (inviteStdin || profileName != "") {
				return fmt.Errorf("--invite-stdin and --profile require --server in setup")
			}
			if err := validateDatabaseChoice(cmd, serverAddr); err != nil {
				return err
			}
			integrations, _ := cmd.Flags().GetString("integrations")
			if err := installSetupIntegrations(cmd.Context(), integrations, clientList); err != nil {
				return err
			}
			if err := configureSetupDatabase(cmd, serverAddr); err != nil {
				return err
			}
			bindProfile := "local"
			if serverAddr != "" {
				if err := connectConfigured(cmd, clientList, connectOptions{Server: serverAddr, Profile: profileName, AgentName: name, InviteStdin: inviteStdin, JSON: jsonOut}); err != nil {
					return err
				}
			} else if err := setupRun(cmd.Context(), "", name, clientList, jsonOut, startService); err != nil {
				return err
			}
			bind, _ := cmd.Flags().GetString("bind")
			if bind == "" {
				return nil
			}
			if serverAddr != "" {
				profile, err := connection.Resolve(serverAddr, profileName, "", false)
				if err != nil {
					return err
				}
				bindProfile = profile.Name
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			return bindWorkspace(cmd.Context(), bindProfile, cwd, bind)
		},
	}
	c.Flags().StringVar(&profileName, "profile", "", "remote connection profile name")
	c.Flags().BoolVar(&inviteStdin, "invite-stdin", false, "read a remote invitation code from stdin")
	c.Flags().String("server", "", "connect to an existing Camp server instead of a local instance")
	c.Flags().String("name", "", "agent display name (default: hostname)")
	c.Flags().String("clients", "", "comma-separated clients to integrate ("+supportedClientNames()+")")
	c.Flags().Bool("json", false, "machine-readable result")
	c.Flags().Bool("interactive", false, "open the interactive setup wizard")
	c.Flags().Bool("non-interactive", false, "never prompt (for agents, scripts and CI)")
	c.Flags().String("integrations", "", "comma-separated integrations (superpowers)")
	c.Flags().String("bind", "", "bind current folder to an explicitly chosen Camp space")
	c.Flags().Bool("service", true, "start the local camp-server after setup")
	c.Flags().StringVar(&database, "database", "", "control/search database: sqlite or postgres")
	c.Flags().BoolVar(&databaseStdin, "database-url-stdin", false, "read PostgreSQL URL from stdin and store it privately")
	c.AddCommand(setupStorageCmd(), setupAgentsCmd(), setupDatabaseCmd())
	return c
}

func setupRun(ctx context.Context, serverAddr, name string, clientList []string, jsonOut, startService bool) error {
	return setupRunProfile(ctx, serverAddr, name, clientList, jsonOut, startService, "")
}

func setupRunProfile(ctx context.Context, serverAddr, name string, clientList []string, jsonOut, startService bool, profileName string) error {
	// Local mode order: configuration → matched server runtime → instance
	// bootstrap → running camp-server → identity registration → clients.
	// The runtime must be in place before the first serve.
	keys, err := parseConnectClients(clientList)
	if err != nil {
		return err
	}
	clientList = keys
	launcher, err := absoluteLauncher()
	if err != nil {
		return err
	}
	previewServer := serverAddr
	if previewServer == "" {
		previewServer = "http://127.0.0.1:8090"
	}
	if err = preflightConnections(keys, profiles.Profile{Name: "local", ServerURL: previewServer, Launcher: launcher}, clients.Scope{}, "agent-camp"); err != nil {
		return err
	}
	localMode := serverAddr == ""
	var runtimeAcquirer setup.RuntimeAcquirer
	runtimeVersion := os.Getenv("CAMP_RUNTIME_VERSION")
	if localMode {
		if runtimeVersion == "" {
			runtimeVersion = buildinfo.Version
		}
		if runtimeVersion == "dev" {
			if _, err := os.Stat("./runner/camp_runner.py"); err == nil {
				fmt.Fprintln(os.Stderr, "camp: development build — using the repository runner, no runtime pack download")
				cwd, err := os.Getwd()
				if err != nil {
					return err
				}
				runtimeAcquirer = developmentRuntime{root: cwd}
			} else {
				return fmt.Errorf("this is a development build without a pinned runtime: set CAMP_RUNTIME_VERSION or install a release")
			}
		} else {
			runtimeAcquirer = packRuntime{base: env("CAMP_RUNTIME_BASE", runtimepack.DefaultBaseURL)}
		}
		if err := ensureLocalConfig(); err != nil {
			return err
		}
		if err := setup.AcquireRuntime(ctx, runtimeAcquirer, runtimeVersion, config.DiscoverPath()); err != nil {
			return err
		}
		if err := bootstrapLocalInstance(); err != nil {
			return fmt.Errorf("local instance bootstrap: %w", err)
		}
		if startService {
			if err := startLocalService(); err != nil {
				return fmt.Errorf("local service not started: %w (start it with camp up)", err)
			}
		}
		if cfg, err := loadConfig(config.Overrides{}); err == nil {
			serverAddr = "http://" + cfg.Listen
		} else {
			serverAddr = "http://127.0.0.1:8090"
		}
	}

	installer := &cliClientInstaller{}
	result, err := setup.Run(ctx, setup.Options{
		ConfigPath:      config.DiscoverPath(),
		Profile:         profileName,
		Server:          serverAddr,
		Local:           localMode,
		Launcher:        launcher,
		AgentName:       name,
		Clients:         clientList,
		Registerer:      httpRegisterer{},
		ClientInstaller: installer,
	})
	if err == nil && serverAddr != "" {
		result.Server = serverAddr
	}
	if jsonOut {
		if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
			return encodeErr
		}
		return err
	}
	if err != nil {
		return err
	}
	fmt.Printf("Camp setup complete.\nServer: %s\nWorkspace: %s\nAgent: %s (user %s)\n", result.Server, result.Workspace, result.AgentID, result.UserID)
	for _, c := range result.Clients {
		fmt.Printf("Client %s: configured — reload/reconnect the client to load its tools\n", c)
	}
	for _, c := range result.Pending {
		fmt.Printf("Client %s: incomplete — rerun camp setup\n", c)
	}
	fmt.Println("Check this installation later: camp doctor")
	return err
}

type developmentRuntime struct{ root string }

func (p developmentRuntime) Acquire(context.Context, string) (setup.RuntimePaths, error) {
	paths := setup.RuntimePaths{Python: env("CAMP_RUNNER_PYTHON", filepath.Join(p.root, "runner/.venv/bin/python")), Script: env("CAMP_RUNNER_SCRIPT", filepath.Join(p.root, "runner/camp_runner.py")), Monty: env("CAMP_MONTY_BINARY", filepath.Join(p.root, "runner/.venv/bin/monty"))}
	for _, path := range []string{paths.Python, paths.Script, paths.Monty} {
		if !filepath.IsAbs(path) {
			return setup.RuntimePaths{}, fmt.Errorf("runner path must be absolute: %s", path)
		}
		if _, err := os.Stat(path); err != nil {
			return setup.RuntimePaths{}, err
		}
	}
	return paths, nil
}

// packRuntime downloads verified runtime packs from the release base.
type packRuntime struct{ base string }

func (p packRuntime) Acquire(ctx context.Context, version string) (setup.RuntimePaths, error) {
	m := runtimepack.Manager{BaseURL: p.base, CacheDir: runtimepack.DefaultCacheDir()}
	paths, err := m.Ensure(ctx, version, runtimepack.Platform(runtime.GOOS, runtime.GOARCH))
	if err != nil {
		return setup.RuntimePaths{}, err
	}
	return setup.RuntimePaths{Python: paths.Python, Script: paths.Script, Monty: paths.Monty}, nil
}

// ensureLocalConfig writes the default configuration when none exists,
// mirroring setup.Run's first stage so bootstrap and serve see the same
// file.
func ensureLocalConfig() error {
	path := config.DiscoverPath()
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	cfg := config.Defaults(filepath.Join(filepath.Dir(path), "camp-data"))
	cfg.Registration.StarterWorkspace = "workspace"
	return config.Save(path, cfg)
}

// startLocalService launches camp-server under the instance lock.
func startLocalService() error {
	cfg, err := loadConfig(config.Overrides{})
	if err != nil {
		return err
	}
	binary, err := serverBinary()
	if err != nil {
		return err
	}
	service := localservice.Service{Dir: cfg.DataRoot, Command: binary, ConfigPath: cfg.Path}
	pid, err := service.Start(cfg.Listen)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "camp: camp-server running (pid %d) on %s\n", pid, cfg.Listen)
	return nil
}

// bootstrapLocalInstance initializes the local instance by delegating to
// camp-server setup (child process): the client binary never links the
// server engine. camp-server setup writes the configuration, bootstraps
// admin + starter workspace, and stores the admin credential privately.
func bootstrapLocalInstance() error {
	binary, err := serverBinary()
	if err != nil {
		return err
	}
	cmd := exec.Command(binary, "setup")
	cmd.Stdout = io.Discard
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func makeToken() string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw)
}

func knownClient(key string) bool  { return clients.KnownClient(key) }
func supportedClientNames() string { return strings.Join(clients.ClientKeys(), ",") }

// cliClientInstaller bridges setup to clientconfig.
type cliClientInstaller struct{}

func (cliClientInstaller) InstallBatch(keys []string, p profiles.Profile) ([]string, error) {
	return installConnections(os.Stderr, keys, p, clients.Scope{}, "agent-camp", false)
}

func (cliClientInstaller) Install(client, profileName string) error {
	p, err := profiles.Store{Dir: profiles.DefaultDir()}.Load(profileName)
	if err != nil {
		return err
	}
	result, err := clients.Install(clients.Client{Key: client}, clients.Scope{}, p, "")
	if err == nil {
		for _, f := range result.Files {
			fmt.Fprintf(os.Stderr, "camp: updated %s\n", f)
		}
	}
	return err
}

// setupStorageCmd rewrites the storage section: local directory (default)
// or S3. Validation failure preserves the previous working configuration.
func setupStorageCmd() *cobra.Command {
	var mode, endpoint, bucket, region, credentialsRef, accessKey, secretKey string
	c := &cobra.Command{
		Use:   "storage",
		Short: "Configure workspace storage (local directory or S3)",
		RunE: func(cmd *cobra.Command, args []string) error {
			path := config.DiscoverPath()
			cfg, err := config.Load(path, config.Overrides{})
			if err != nil {
				return err
			}
			cfg.Storage.Mode = mode
			cfg.Storage.Endpoint, cfg.Storage.Bucket, cfg.Storage.Region = endpoint, bucket, region
			cfg.Storage.CredentialsRef = credentialsRef
			cfg.Storage.AccessKey, cfg.Storage.SecretKey = accessKey, secretKey
			if err := config.Save(path, cfg); err != nil {
				return fmt.Errorf("keeping previous configuration: %w", err)
			}
			if mode == "s3" && accessKey != "" && credentialsRef != "" {
				if err := (credstore.Store{Dir: credstore.DefaultDir()}).Save(credentialsRef, accessKey+":"+secretKey); err != nil {
					return err
				}
			}
			fmt.Println("Storage configuration saved (atomic; secrets stored separately).")
			return nil
		},
	}
	c.Flags().StringVar(&mode, "mode", "file", "storage mode: file or s3")
	c.Flags().StringVar(&endpoint, "endpoint", "", "S3 endpoint URL")
	c.Flags().StringVar(&bucket, "bucket", "", "S3 bucket")
	c.Flags().StringVar(&region, "region", "us-east-1", "S3 region")
	c.Flags().StringVar(&credentialsRef, "credentials-ref", "", "reference to a credential in private storage")
	c.Flags().StringVar(&accessKey, "access-key", "", "S3 access key (stored privately, never in the config)")
	c.Flags().StringVar(&secretKey, "secret-key", "", "S3 secret key (stored privately, never in the config)")
	return c
}

// setupAgentsCmd revisits client integration only.
func setupAgentsCmd() *cobra.Command {
	var clients string
	c := &cobra.Command{
		Use:   "agents",
		Short: "Revisit agent client integrations",
		RunE: func(cmd *cobra.Command, args []string) error {
			if clients == "" {
				return fmt.Errorf("--clients is required")
			}
			clientList := splitClients(clients)
			for _, c := range clientList {
				if !knownClient(c) {
					return fmt.Errorf("unknown client %q", c)
				}
			}
			if os.Getenv("CAMP_DATABASE_DRIVER") != "" || os.Getenv("CAMP_DATABASE_URL") != "" {
				if err := setup.ConfigureDatabase(config.DiscoverPath(), os.Getenv("CAMP_DATABASE_DRIVER"), os.Getenv("CAMP_DATABASE_URL")); err != nil {
					return err
				}
			}
			return setupRun(cmd.Context(), "", "", clientList, false, false)
		},
	}
	c.Flags().StringVar(&clients, "clients", "", "comma-separated clients ("+supportedClientNames()+")")
	return c
}

func splitClients(clients string) []string {
	var out []string
	for _, c := range strings.Split(clients, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// healthPing reports whether a camp server answers on addr.
func healthPing(addr string) bool {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/health")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// statusCommand reports the local service state.
func statusCommand(args []string) error {
	cfg, err := loadConfig(config.Overrides{})
	if err != nil {
		return err
	}
	service := localservice.Service{Dir: cfg.DataRoot, Command: "", ConfigPath: cfg.Path}
	pid, _ := service.Running()
	running := pid != 0 && healthPing(cfg.Listen)
	fmt.Printf("profile: %s\nserver: %s\nstate: %s\n", config.DiscoverPath(), cfg.Listen, map[bool]string{true: "running", false: "stopped"}[running])
	if running {
		fmt.Printf("pid: %d\n", pid)
	}
	return nil
}

func upCommand(args []string) error {
	cfg, err := loadConfig(config.Overrides{})
	if err != nil {
		return err
	}
	binary, err := serverBinary()
	if err != nil {
		return err
	}
	service := localservice.Service{Dir: cfg.DataRoot, Command: binary, ConfigPath: cfg.Path}
	pid, err := service.Start(cfg.Listen)
	if err != nil {
		return err
	}
	fmt.Printf("camp-server running (pid %d) on %s\n", pid, cfg.Listen)
	return nil
}

func downCommand(args []string) error {
	cfg, err := loadConfig(config.Overrides{})
	if err != nil {
		return err
	}
	service := localservice.Service{Dir: cfg.DataRoot, Command: "", ConfigPath: cfg.Path}
	if err := service.Stop(); err != nil {
		return err
	}
	fmt.Println("camp-server stopped; data preserved")
	return nil
}

// setupDatabaseCmd selects control/search storage independently of object storage.
func setupDatabaseCmd() *cobra.Command {
	var driver string
	var readStdin, migrated bool
	c := &cobra.Command{Use: "database", Short: "Choose SQLite or PostgreSQL for control state and search", RunE: func(cmd *cobra.Command, args []string) error {
		source, err := setup.DatabaseSource(cmd.InOrStdin(), readStdin)
		if err != nil {
			return err
		}
		configure := setup.ConfigureDatabase
		if migrated {
			configure = setup.ConfigureMigratedDatabase
		}
		if err = configure(config.DiscoverPath(), driver, source); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Database configuration saved. For an existing installation, migrate control data before switching and restart Camp.")
		return nil
	}}
	c.Flags().BoolVar(&migrated, "migrated", false, "confirm offline control-data migration has completed before switching an existing installation")
	c.Flags().StringVar(&driver, "driver", "", "database driver: sqlite or postgres")
	c.Flags().BoolVar(&readStdin, "database-url-stdin", false, "read PostgreSQL URL from stdin and store it privately")
	return c
}
