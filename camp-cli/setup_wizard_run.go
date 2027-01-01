package campcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/setup"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/spf13/cobra"
)

type wizardOperations struct {
	Setup, Connect, Bind func(context.Context, setupChoices) error
	Install              func(context.Context, sp.Plan) error
	Check                func(context.Context, string) error
}

func executeWizardChoices(ctx context.Context, c setupChoices, p *sp.Plan, ops wizardOperations) error {
	if c.Action == "doctor" {
		return ops.Check(ctx, c.Profile)
	}
	if err := preflightSetupClients(c.Clients, c.Server, c.Profile); err != nil {
		return err
	}
	if (c.Action == "setup" || c.Action == "agents") && !c.UseProfile && c.Server == "" {
		if err := setup.CheckDatabasePaths(config.DiscoverPath(), c.Database, os.Getenv("CAMP_DATABASE_URL") != ""); err != nil {
			return err
		}
	}
	if c.Superpowers {
		if p == nil {
			return fmt.Errorf("Superpowers preview is required")
		}
		if err := ops.Install(ctx, *p); err != nil {
			return err
		}
	}
	if c.Action == "integrations" {
		if err := ops.Connect(ctx, c); err != nil {
			return err
		}
	} else {
		if err := ops.Setup(ctx, c); err != nil {
			return err
		}
		if !c.UseProfile && c.Profile == "" {
			c.Profile = "local"
		}
	}
	if c.Bind {
		if err := ops.Bind(ctx, c); err != nil {
			return fmt.Errorf("Camp is configured; folder binding remains incomplete: %w", err)
		}
	}
	return ops.Check(ctx, c.Profile)
}
func wizardDefaults() (setupChoices, []profiles.Profile, map[string]bool, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return setupChoices{}, nil, nil, err
	}
	c := setupChoices{Action: "setup", Profile: "local", Repo: cwd, StartService: true}
	store := profiles.Store{Dir: profiles.DefaultDir()}
	names, err := store.List()
	if err != nil {
		return c, nil, nil, err
	}
	var saved []profiles.Profile
	for _, name := range names {
		p, err := store.Load(name)
		if err != nil {
			continue
		}
		server, err := setup.NormalizeServer(p.ServerURL)
		if err != nil {
			continue
		}
		p.ServerURL = server
		saved = append(saved, p)
	}
	for _, p := range saved {
		if p.Name == "local" {
			c.Server = p.ServerURL
		}
	}
	if c.Server == "" && len(saved) == 1 {
		c.Profile = saved[0].Name
		c.Server = saved[0].ServerURL
	}
	detected := map[string]bool{}
	commands := map[string]string{"claude-code": "claude", "codex": "codex", "cursor": "cursor", "hermes": "hermes", "gemini": "gemini", "opencode": "opencode"}
	for key, command := range commands {
		if _, err := exec.LookPath(command); err == nil {
			detected[key] = true
			c.Clients = append(c.Clients, key)
		}
	}
	// Keep stable display/default order, independent of map iteration.
	var ordered []string
	for _, key := range clients.ClientKeys() {
		if detected[key] {
			ordered = append(ordered, key)
		}
	}
	c.Clients = ordered
	data, err := os.ReadFile(filepath.Join(config.ClientDir(), "setup-wizard.json"))
	if err == nil {
		var prior struct {
			Version int
			Choices setupChoices
		}
		if json.Unmarshal(data, &prior) != nil || prior.Version != 1 {
			return c, saved, detected, fmt.Errorf("saved setup choices are invalid")
		}
		c.Server = ""
		if prior.Choices.Server != "" {
			server, err := setup.NormalizeServer(prior.Choices.Server)
			if err != nil {
				return c, saved, detected, err
			}
			c.Server = server
		}
		for _, p := range saved {
			if p.Name == prior.Choices.Profile {
				c.Profile = p.Name
				break
			}
		}
		c.Name = prior.Choices.Name
		c.Superpowers = prior.Choices.Superpowers
		c.Clients = nil
		for _, key := range prior.Choices.Clients {
			if clients.KnownClient(key) {
				c.Clients = append(c.Clients, key)
			}
		}
	} else if !os.IsNotExist(err) {
		return c, saved, detected, err
	}
	return c, saved, detected, nil
}
func saveWizardChoices(c setupChoices) error {
	data, _ := json.MarshalIndent(struct {
		Version int
		Choices setupChoices
	}{1, c}, "", "  ")
	dir := config.ClientDir()
	if os.MkdirAll(dir, 0700) != nil {
		return fmt.Errorf("could not save setup choices")
	}
	f, err := os.CreateTemp(dir, ".setup-wizard-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "setup-wizard.json"))
}
func interactiveSetup(cmd *cobra.Command, clientOnly bool) error {
	initial, saved, detected, err := wizardDefaults()
	if err != nil {
		return err
	}
	// Explicit flags seed the wizard, preserving the user's automation choices.
	if cmd.Flags().Changed("server") {
		initial.Server, _ = cmd.Flags().GetString("server")
	}
	if cmd.Flags().Changed("clients") {
		s, _ := cmd.Flags().GetString("clients")
		initial.Clients = splitClients(s)
	}
	if cmd.Flags().Changed("name") {
		initial.Name, _ = cmd.Flags().GetString("name")
	}
	initial.StartService, _ = cmd.Flags().GetBool("service")
	if cmd.Flags().Changed("integrations") {
		keys, _ := cmd.Flags().GetString("integrations")
		if err := validateIntegrations(keys); err != nil {
			return err
		}
		initial.Superpowers = hasIntegration(keys, "superpowers")
		initial.Herdr = hasIntegration(keys, "herdr")
	}
	if cmd.Flags().Changed("bind") {
		initial.BindSpace, _ = cmd.Flags().GetString("bind")
		initial.Bind = initial.BindSpace != ""
	}
	for _, key := range initial.Clients {
		if !clients.KnownClient(key) {
			return fmt.Errorf("unknown client %q", key)
		}
	}
	initial.Database, _ = cmd.Flags().GetString("database")
	if initial.Database == "" {
		initial.Database = os.Getenv("CAMP_DATABASE_DRIVER")
	}
	if initial.Database == "" && os.Getenv("CAMP_DATABASE_URL") != "" {
		initial.Database = "postgres"
	}
	choices, plan, approved, err := runSetupWizard(cmd, initial, saved, detected, clientOnly)
	if err != nil {
		return err
	}
	if !approved {
		return nil
	}
	if !choices.UseProfile {
		if choices.Server == "" {
			choices.Profile = "local"
		} else {
			profile, err := connection.Resolve(choices.Server, "", "", false)
			if err != nil {
				return err
			}
			choices.Profile = profile.Name
		}
	}
	if choices.Action == "integrations" {
		p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(choices.Profile)
		if err != nil {
			return fmt.Errorf("create a saved Camp connection with full setup first")
		}
		endpoint, normalizeErr := setup.NormalizeServer(p.ServerURL)
		if normalizeErr != nil || endpoint != choices.Server {
			return fmt.Errorf("selected saved connection changed; rerun setup")
		}
	}
	if (choices.Action == "setup" || choices.Action == "agents") && !choices.UseProfile {
		if err := validateDatabaseChoice(cmd, choices.Server); err != nil {
			return err
		}
	}
	ops := setupWizardOperations(cmd)
	if err := executeWizardChoices(cmd.Context(), choices, plan, ops); err != nil {
		return err
	}
	if choices.Action == "doctor" {
		return nil
	}
	if choices.Herdr {
		if err := configureHerdr(cmd, choices.Profile); err != nil {
			return err
		}
	}
	if err := saveWizardChoices(choices); err != nil {
		return err
	}
	if choices.Superpowers && !choices.Bind {
		fmt.Fprintln(cmd.OutOrStdout(), "Start a new agent session to discover Camp spaces. Choose where to save when you start work.")
	}
	return nil
}
func setupWizardOperations(cmd *cobra.Command) wizardOperations {
	return wizardOperations{
		Install: func(ctx context.Context, p sp.Plan) error {
			fmt.Fprintln(cmd.OutOrStdout(), "Preparing pinned Superpowers source and native client registration…")
			if err := sp.Apply(ctx, p); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Superpowers configured. Reload the selected clients to activate it.")
			return nil
		},
		Setup: func(ctx context.Context, c setupChoices) error {
			if c.UseProfile {
				if len(c.Clients) == 0 {
					return nil
				}
				return connectMultiple(cmd.OutOrStdout(), c.Clients, c.Server, c.Profile, "", false, false)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Configuring Camp and selected agents…")
			if err := configureSetupDatabase(cmd, c.Server); err != nil {
				return err
			}
			if c.Server != "" {
				return connectConfigured(cmd, c.Clients, connectOptions{Server: c.Server, Profile: c.Profile, AgentName: c.Name})
			}
			return setupRunProfile(ctx, c.Server, c.Name, c.Clients, false, c.StartService, c.Profile)
		},
		Connect: func(ctx context.Context, c setupChoices) error {
			fmt.Fprintln(cmd.OutOrStdout(), "Connecting selected agents to the saved Camp profile…")
			if len(c.Clients) == 0 {
				return nil
			}
			return connectMultiple(cmd.OutOrStdout(), c.Clients, c.Server, c.Profile, "", false, false)
		},
		Bind: func(ctx context.Context, c setupChoices) error {
			if c.BindSpace != "" {
				return bindWorkspace(ctx, c.Profile, c.Repo, c.BindSpace)
			}
			return interactiveBind(cmd, c.Profile, c.Repo)
		},
		Check: func(ctx context.Context, profile string) error {
			fmt.Fprintln(cmd.OutOrStdout(), "Checking Camp connection (read-only)…")
			return checkWizardProfile(ctx, cmd.OutOrStdout(), profile)
		},
	}
}

func checkWizardProfile(ctx context.Context, out io.Writer, name string) error {
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(name)
	if err != nil {
		return fmt.Errorf("profile %q is unavailable; run full setup first", name)
	}
	token, err := (credstore.Store{Dir: credstore.DefaultDir()}).Load(p.CredentialRef)
	if err != nil {
		return fmt.Errorf("profile credential is unavailable")
	}
	state, detail := checkServer(p.ServerURL, token)
	fmt.Fprintf(out, "Camp profile %s: %s\n", name, state)
	if state != "reachable+authorized" {
		return fmt.Errorf("installation configured but verification is incomplete: %s", detail)
	}
	client, err := workspace.Open(ctx, name)
	if err != nil {
		return fmt.Errorf("HTTP identity verified, but Camp MCP verification failed: %w", err)
	}
	defer client.Close()
	if _, err = client.Map(ctx, workspace.MapRequest{}); err != nil {
		return fmt.Errorf("Camp MCP discovery failed: %w", err)
	}
	fmt.Fprintln(out, "Camp HTTP identity and MCP verified. Client reload may still be needed.")
	return nil
}
func validateDatabaseChoice(cmd *cobra.Command, server string) error {
	driver, _ := cmd.Flags().GetString("database")
	stdin, _ := cmd.Flags().GetBool("database-url-stdin")
	effectiveDriver := driver
	if effectiveDriver == "" {
		effectiveDriver = os.Getenv("CAMP_DATABASE_DRIVER")
	}
	if effectiveDriver != "" && effectiveDriver != "sqlite" && effectiveDriver != "postgres" {
		return fmt.Errorf("database driver must be sqlite or postgres")
	}
	if server != "" && (driver != "" || stdin || os.Getenv("CAMP_DATABASE_DRIVER") != "" || os.Getenv("CAMP_DATABASE_URL") != "") {
		return fmt.Errorf("database options configure a local server; choose local Camp or omit them")
	}
	return nil
}
func configureSetupDatabase(cmd *cobra.Command, server string) error {
	if err := validateDatabaseChoice(cmd, server); err != nil {
		return err
	}
	driver, _ := cmd.Flags().GetString("database")
	stdin, _ := cmd.Flags().GetBool("database-url-stdin")
	if driver == "" && !stdin && os.Getenv("CAMP_DATABASE_DRIVER") == "" && os.Getenv("CAMP_DATABASE_URL") == "" {
		return nil
	}
	source, err := setup.DatabaseSource(cmd.InOrStdin(), stdin)
	if err != nil {
		return err
	}
	return setup.ConfigureDatabase(config.DiscoverPath(), driver, source)
}
func validateIntegrations(keys string) error {
	for _, key := range splitClients(keys) {
		if key != "superpowers" && key != "herdr" {
			return fmt.Errorf("unknown integration %q (supported: superpowers, herdr)", key)
		}
	}
	return nil
}
func installSetupIntegrations(ctx context.Context, keys string, clientList []string) error {
	if strings.TrimSpace(keys) == "" {
		return nil
	}
	if err := validateIntegrations(keys); err != nil {
		return err
	}
	if !hasIntegration(keys, "superpowers") {
		return nil
	}
	p, err := sp.Preview(clientList)
	if err != nil {
		return err
	}
	return sp.Apply(ctx, p)
}

func hasIntegration(keys, selected string) bool {
	for _, key := range splitClients(keys) {
		if key == selected {
			return true
		}
	}
	return false
}
