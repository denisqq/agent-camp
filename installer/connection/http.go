// Package connection establishes and resumes verified Camp device profiles.
package connection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrInvitationRequired    = errors.New("invitation_required")
	ErrInvitationDenied      = errors.New("Camp connection rejected (HTTP 403); pending attempt is preserved")
	ErrPendingInvitation     = errors.New("a different invitation is pending; resume it or use --reset-pending")
	ErrPendingInvitationName = errors.New("pending attempt uses a different agent name; resume it or use --reset-pending")
)

type Request struct {
	ClaimID    string `json:"claim_id"`
	Credential string `json:"credential"`
	Name       string `json:"name"`
	Client     string `json:"client,omitempty"`
	Invitation string `json:"invitation,omitempty"`
}
type Result struct {
	UserID    string `json:"user_id"`
	AgentID   string `json:"agent_id"`
	Workspace string `json:"workspace"`
}

type Transport interface {
	Provision(context.Context, string, string, Request) (Result, error)
	Verify(context.Context, string, string) error
}

type HTTP struct{ Client *http.Client }

func (h HTTP) client() *http.Client {
	c := http.Client{Timeout: 30 * time.Second}
	if h.Client != nil {
		c = *h.Client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}
func NormalizeServer(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("invalid Camp server URL")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}
func SecureServer(server string) error {
	u, err := url.Parse(server)
	if err != nil {
		return fmt.Errorf("invalid Camp server URL")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if u.Scheme != "https" && !(u.Scheme == "http" && (strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()))) {
		return fmt.Errorf("Camp credentials require HTTPS outside loopback")
	}
	return nil
}
func (h HTTP) Provision(ctx context.Context, server, token string, in Request) (Result, error) {
	var out Result
	if err := SecureServer(server); err != nil {
		return out, err
	}
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, "POST", server+"/v1/connections", bytes.NewReader(body))
	if err != nil {
		return out, fmt.Errorf("invalid Camp server URL")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.client().Do(req)
	if err != nil {
		return out, fmt.Errorf("Camp connection request failed; rerun to resume")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure)
		if resp.StatusCode == 403 && failure.Error == "invitation_required" {
			return out, ErrInvitationRequired
		}
		if resp.StatusCode == http.StatusForbidden && in.Invitation != "" {
			return out, ErrInvitationDenied
		}
		if resp.StatusCode == 404 {
			return out, fmt.Errorf("server does not support device connections; upgrade the Camp server")
		}
		return out, fmt.Errorf("Camp connection rejected (HTTP %d); pending attempt is preserved", resp.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.UserID == "" || out.AgentID == "" || out.Workspace == "" {
		return Result{}, fmt.Errorf("incomplete Camp connection response; rerun to resume")
	}
	return out, nil
}
func (h HTTP) Verify(ctx context.Context, server, token string) error {
	if err := SecureServer(server); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", server+"/v1/identity", nil)
	if err != nil {
		return fmt.Errorf("invalid Camp server URL")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := h.client().Do(req)
	if err != nil {
		return fmt.Errorf("Camp identity check failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Camp credential rejected (HTTP %d)", resp.StatusCode)
	}
	return nil
}
