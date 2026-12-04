package camp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type ConnectionService struct {
	Registrations *RegistrationService
	Claims        ConnectionStore
}

func connectionSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func (s *ConnectionService) administrator(ctx context.Context, p Principal, workspace string) (Principal, error) {
	current, err := s.Registrations.Auth.Current(ctx, p)
	if err != nil || current.Role != "admin" || !contains(current.Spaces, workspace) {
		return Principal{}, ErrDenied
	}
	for _, scope := range []string{"read", "write", "propose"} {
		if !contains(current.Scopes, scope) {
			return Principal{}, ErrDenied
		}
	}
	return current, nil
}
func (s *ConnectionService) CreateInvitation(ctx context.Context, p Principal, ttl time.Duration) (Invitation, string, error) {
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	if ttl <= 0 || ttl > 24*time.Hour {
		return Invitation{}, "", ErrInvalid
	}
	workspace := s.Registrations.Policy.StarterWorkspace
	p, err := s.administrator(ctx, p, workspace)
	if err != nil {
		return Invitation{}, "", err
	}
	u, err := s.Registrations.Identities.User(ctx, OwnerUserID)
	if err != nil || u.Disabled {
		return Invitation{}, "", ErrDenied
	}
	snap, err := s.Registrations.Store.Load(ctx, workspace)
	if err != nil {
		return Invitation{}, "", err
	}
	if snap.Space.Kind == "shared" {
		return Invitation{}, "", ErrDenied
	}
	secret, err := connectionSecret()
	if err != nil {
		return Invitation{}, "", err
	}
	expiry := time.Now().Add(ttl)
	if expiry.After(p.Expires) {
		expiry = p.Expires
	}
	inv := Invitation{ID: ID(), SecretHash: digest(secret), OwnerID: OwnerUserID, Workspace: workspace, IssuerHash: p.TokenHash, Expires: expiry}
	if err = s.Claims.CreateInvitation(ctx, inv); err != nil {
		return Invitation{}, "", err
	}
	return inv, inv.ID + "." + secret, nil
}
func (s *ConnectionService) RevokeInvitation(ctx context.Context, p Principal, id string) error {
	inv, err := s.Claims.Invitation(ctx, id)
	if err != nil {
		return err
	}
	if _, err = s.administrator(ctx, p, inv.Workspace); err != nil {
		return err
	}
	return s.Claims.RevokeInvitation(ctx, id)
}

func (s *ConnectionService) Connect(ctx context.Context, caller *Principal, req ConnectionRequest) (ConnectionResult, error) {
	req.Name = strings.TrimSpace(req.Name)
	credential, err := hex.DecodeString(req.Credential)
	if err != nil || len(credential) != 32 || !safeID.MatchString(req.ClaimID) || len(req.ClaimID) > 128 || req.Name == "" || len(req.Name) > 64 || len(req.Client) > 64 || len(req.Invitation) > 200 {
		return ConnectionResult{}, ErrInvalid
	}
	if caller != nil && req.Invitation != "" {
		return ConnectionResult{}, ErrInvalid
	}
	issuer := ""
	if caller != nil {
		issuer = caller.TokenHash
	}
	fingerprintRaw, _ := json.Marshal(struct {
		Request ConnectionRequest
		Issuer  string
	}{req, issuer})
	fingerprint := digest(string(fingerprintRaw))
	prior, loadErr := s.Claims.Claim(ctx, req.ClaimID)
	if loadErr != nil && !errors.Is(loadErr, ErrNotFound) {
		return ConnectionResult{}, loadErr
	}
	if loadErr == nil && prior.Fingerprint != fingerprint {
		return ConnectionResult{}, ErrConflict
	}
	now := time.Now().UTC()
	c := ConnectionClaim{ID: req.ClaimID, Fingerprint: fingerprint, CredentialHash: digest(req.Credential), Workspace: s.Registrations.Policy.StarterWorkspace, Expires: now.Add(24 * time.Hour)}
	if loadErr == nil {
		c = prior
	}
	switch {
	case req.Invitation != "":
		id, secret, ok := strings.Cut(req.Invitation, ".")
		if !ok {
			return ConnectionResult{}, ErrDenied
		}
		inv, err := s.Claims.Invitation(ctx, id)
		if err != nil || inv.Revoked || subtle.ConstantTimeCompare([]byte(inv.SecretHash), []byte(digest(secret))) != 1 || (!c.Completed && !now.Before(inv.Expires)) {
			return ConnectionResult{}, ErrDenied
		}
		c.Mode = "invitation"
		c.InvitationID = inv.ID
		c.IssuerHash = inv.IssuerHash
		c.Workspace = inv.Workspace
		_, err = s.administrator(ctx, Principal{TokenHash: inv.IssuerHash}, inv.Workspace)
		if err != nil {
			return ConnectionResult{}, err
		}
		u, err := s.Registrations.Identities.User(ctx, inv.OwnerID)
		if err != nil || u.Disabled {
			return ConnectionResult{}, ErrDenied
		}
		c.User = u
		if !c.Completed {
			c.Expires = inv.Expires
		}
	case caller != nil:
		p, err := s.administrator(ctx, *caller, c.Workspace)
		if err != nil {
			return ConnectionResult{}, err
		}
		c.Mode = "admin"
		c.IssuerHash = p.TokenHash
		u, err := s.Registrations.Identities.User(ctx, OwnerUserID)
		if err != nil || u.Disabled {
			return ConnectionResult{}, ErrDenied
		}
		c.User = u
	default:
		if !c.Completed && s.Registrations.Policy.Mode != "open" {
			return ConnectionResult{}, ErrInvitationRequired
		}
		c.Mode = "open"
		if loadErr != nil {
			c.User = User{ID: "user-" + ID(), DisplayName: req.Name, CreatedAt: now}
		}
	}
	if c.Workspace == "" {
		return ConnectionResult{}, ErrDenied
	}
	if loadErr != nil {
		c.Agent = Agent{ID: "agent-" + ID(), OwnerUserID: c.User.ID, DisplayName: req.Name, Client: req.Client, CreatedAt: now, Status: AgentPending, ConnectionClaimID: c.ID}
	}
	c, err = s.Claims.ReserveClaim(ctx, c)
	if err != nil {
		return ConnectionResult{}, err
	}
	expiry := c.Agent.CreatedAt.AddDate(1, 0, 0)
	if c.IssuerHash != "" {
		p, err := s.Registrations.Auth.Current(ctx, Principal{TokenHash: c.IssuerHash})
		if err != nil {
			return ConnectionResult{}, ErrDenied
		}
		if expiry.After(p.Expires) {
			expiry = p.Expires
		}
	}
	principal := Principal{Subject: c.Agent.ID, AgentID: c.Agent.ID, TokenHash: c.CredentialHash, ParentHash: c.IssuerHash, Role: "writer", Spaces: []string{c.Workspace}, Scopes: []string{"read", "write", "propose"}, Expires: expiry}
	if !c.Completed {
		registration := *s.Registrations
		registration.Policy.StarterWorkspace = c.Workspace
		if err = registration.grantWorkspaceReceipt(ctx, c.Agent.ID, digest("connection-grant/"+c.ID), c.Fingerprint); err != nil {
			return ConnectionResult{}, err
		}
	}
	if err = s.Claims.FinalizeClaim(ctx, c, principal, func() error {
		if c.Mode == "open" && s.Registrations.Policy.Mode != "open" {
			return ErrInvitationRequired
		}
		return nil
	}); err != nil {
		return ConnectionResult{}, err
	}
	return c.Result(), nil
}
