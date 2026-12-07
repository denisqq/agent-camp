package campcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/spf13/cobra"
)

func invitationAuthority(profile string) (string, string, error) {
	creds := credstore.Store{Dir: credstore.DefaultDir()}
	if profile != "" {
		p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profile)
		if err != nil {
			return "", "", err
		}
		server, err := connection.NormalizeServer(p.ServerURL)
		if err != nil {
			return "", "", err
		}
		if err = connection.SecureServer(server); err != nil {
			return "", "", err
		}
		token, err := creds.Load(p.CredentialRef)
		return server, token, err
	}
	if _, err := os.Stat(configPath()); err != nil {
		return "", "", fmt.Errorf("no local Camp configuration; use --profile for a saved administrator connection")
	}
	cfg, err := loadConfig(config.Overrides{})
	if err != nil {
		return "", "", err
	}
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return "", "", fmt.Errorf("local Camp listen address is invalid")
	}
	token, err := creds.Load(credstore.ServerAdminRef(cfg))
	if err != nil {
		return "", "", fmt.Errorf("local administrator credential unavailable; run camp server setup or use --profile")
	}
	return "http://127.0.0.1:" + port, token, nil
}

func inviteCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "invite", Short: "Invite another device to your Camp"}
	var profile, publicURL string
	var ttl time.Duration
	create := &cobra.Command{Use: "create", Args: cobra.NoArgs, Short: "Create a one-time device invitation", RunE: func(cmd *cobra.Command, args []string) error {
		if ttl < time.Second || ttl > 24*time.Hour {
			return fmt.Errorf("invitation lifetime must be between 1s and 24h")
		}
		server, token, err := invitationAuthority(profile)
		if err != nil {
			return err
		}
		target := publicURL
		if target == "" {
			target = server
		}
		target, err = connection.NormalizeServer(target)
		if err != nil {
			return err
		}
		if err = connection.SecureServer(target); err != nil {
			return err
		}
		raw, err := invitationRequest(cmd, "POST", server+"/v1/admin/invitations", token, map[string]int64{"ttl_seconds": int64(ttl / time.Second)})
		if err != nil {
			return err
		}
		var result struct {
			ID      string    `json:"id"`
			Code    string    `json:"code"`
			Expires time.Time `json:"expires"`
		}
		if json.Unmarshal(raw, &result) != nil || result.ID == "" || result.Code == "" {
			return fmt.Errorf("incomplete invitation response")
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Invitation: %s\nExpires: %s\nCode: %s\nConnect on the other device: camp connect <client> [client...] --server %s\n", result.ID, result.Expires.UTC().Format(time.RFC3339), result.Code, target)
		return nil
	}}
	create.Flags().StringVar(&profile, "profile", "", "saved administrator profile (default: local server admin)")
	create.Flags().StringVar(&publicURL, "public-url", "", "server URL shown to the invited device; never redirects administrator authentication")
	create.Flags().DurationVar(&ttl, "ttl", 15*time.Minute, "invitation lifetime (maximum 24h)")
	var revokeProfile string
	revoke := &cobra.Command{Use: "revoke <id>", Args: cobra.ExactArgs(1), Short: "Revoke an invitation", RunE: func(cmd *cobra.Command, args []string) error {
		if strings.ContainsAny(args[0], "/\\?#\r\n") || args[0] == "" {
			return fmt.Errorf("invalid invitation id")
		}
		server, token, err := invitationAuthority(revokeProfile)
		if err != nil {
			return err
		}
		if _, err = invitationRequest(cmd, "DELETE", server+"/v1/admin/invitations/"+args[0], token, nil); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Invitation revoked.")
		return nil
	}}
	revoke.Flags().StringVar(&revokeProfile, "profile", "", "saved administrator profile (default: local server admin)")
	cmd.AddCommand(create, revoke)
	return cmd
}
func invitationRequest(cmd *cobra.Command, method, endpoint, token string, value any) ([]byte, error) {
	var body io.Reader
	if value != nil {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(cmd.Context(), method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("invalid invitation endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not contact Camp for invitation management")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("invitation request rejected (HTTP %d); administrator access is required", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 4096))
}
