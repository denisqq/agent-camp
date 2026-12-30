package campcli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/spf13/cobra"
)

// doctorCmd reports installation health; read-only unless --write.
func doctorCmd() *cobra.Command {
	var profileName string
	var write, jsonOut bool
	c := &cobra.Command{
		Use:   "doctor",
		Short: "Check the installation: profiles, server reachability, credentials",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !write {
				return doctorRun(profileName, jsonOut)
			}
			reports, passed := doctorWriteReports(cmd.Context(), profiles.DefaultDir(), credstore.DefaultDir(), profileName, cmd.Flags().Changed("profile"))
			if jsonOut {
				if err := json.NewEncoder(cmd.OutOrStdout()).Encode(reports); err != nil {
					return err
				}
			} else {
				writeDoctorReport(cmd.OutOrStdout(), reports)
			}
			if !passed {
				return errDoctorReported
			}
			return nil
		},
	}
	c.Flags().StringVar(&profileName, "profile", "", "profile to check (default: all saved profiles)")
	c.Flags().BoolVar(&write, "write", false, "commit a diagnostic write per profile and leave a deletion in history")
	c.Flags().BoolVar(&jsonOut, "json", false, "machine-readable output for agent-driven setup")
	return c
}

// doctorReport is one checked profile: state is reachable+authorized,
// reachable+unauthorized, unreachable or configured.
type report struct {
	WriteStatus string `json:"write_status,omitempty"`
	Workspace   string `json:"workspace,omitempty"`
	ChangeID    string `json:"change_id,omitempty"`
	ProbePath   string `json:"probe_path,omitempty"`
	Profile     string `json:"profile"`
	Server      string `json:"server"`
	AgentID     string `json:"agent_id,omitempty"`
	State       string `json:"state"`
	Detail      string `json:"detail,omitempty"`

	// hint: a Codex configuration carries this profile's bridge, so the
	// approval hint applies to it.
	hint bool
}

func doctorRun(profileName string, jsonOut bool) error {

	var reports []report
	profileStore := profiles.Store{Dir: profiles.DefaultDir()}
	credStore := credstore.Store{Dir: credstore.DefaultDir()}
	entries, _ := os.ReadDir(profileStore.Dir)
	checked := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "profile-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		profile := strings.TrimSuffix(strings.TrimPrefix(name, "profile-"), ".json")
		if profileName != "" && profile != profileName {
			continue
		}
		if checked[profile] {
			continue
		}
		checked[profile] = true
		p, err := profileStore.Load(profile)
		if err != nil {
			reports = append(reports, report{Profile: profile, State: "configured", Detail: "profile unreadable: " + err.Error()})
			continue
		}
		r := report{Profile: p.Name, Server: p.ServerURL, AgentID: p.AgentID, hint: clients.CodexConfigured(p)}
		token, credErr := credStore.Load(p.CredentialRef)
		switch {
		case credErr != nil:
			r.State, r.Detail = "configured", "credential unavailable — registration needs attention"
		default:
			status, detail := checkServer(p.ServerURL, token)
			r.State, r.Detail = status, detail
		}
		reports = append(reports, r)
	}
	if len(reports) == 0 {
		reports = append(reports, report{Profile: profileName, State: "configured", Detail: "no saved profiles; run camp register or camp setup"})
	}

	if jsonOut {
		return json.NewEncoder(os.Stdout).Encode(reports)
	}
	writeDoctorReport(os.Stdout, reports)
	return nil
}

// writeDoctorReport renders the human-readable report. The approval hint is a
// separate line printed once, after the first profile whose Codex
// configuration carries its bridge; it is never part of the JSON output.
func writeDoctorReport(w io.Writer, reports []report) {
	shown := false
	for _, r := range reports {
		fmt.Fprintf(w, "profile %s → %s\n  server: %s\n  state: %s\n", r.Profile, r.Server, r.Server, r.State)
		if r.WriteStatus != "" {
			fmt.Fprintln(w, "  write_status:", r.WriteStatus)
			if r.Workspace != "" {
				fmt.Fprintln(w, "  workspace:", r.Workspace)
			}
			if r.ChangeID != "" {
				fmt.Fprintf(w, "  change_id: %s\n  probe_path: %s\n", r.ChangeID, r.ProbePath)
			}
		}
		if r.Detail != "" {
			fmt.Fprintf(w, "  detail: %s\n", r.Detail)
		}
		if r.hint && !shown {
			fmt.Fprintln(w, clients.CodexDoctorHint)
			shown = true
		}
	}
}

func checkServer(server, token string) (string, string) {
	req, _ := http.NewRequest(http.MethodGet, strings.TrimSuffix(server, "/")+"/v1/identity", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "unreachable", "server did not answer: " + err.Error()
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		return "reachable+authorized", ""
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "reachable+unauthorized", "credential rejected — registration needs attention; no admin fallback exists"
	default:
		return "unreachable", fmt.Sprintf("health: %d", resp.StatusCode)
	}
}
