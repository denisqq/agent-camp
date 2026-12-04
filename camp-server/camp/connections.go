package camp

import (
	"context"
	"errors"
	"time"
)

var ErrInvitationRequired = errors.New("invitation_required")

// Invitation contains only a hash of the one-time secret.
type Invitation struct {
	ID         string    `json:"id"`
	SecretHash string    `json:"secret_hash"`
	OwnerID    string    `json:"owner_id"`
	Workspace  string    `json:"workspace"`
	IssuerHash string    `json:"issuer_hash"`
	Expires    time.Time `json:"expires"`
	Revoked    bool      `json:"revoked"`
}

type ConnectionRequest struct {
	ClaimID    string `json:"claim_id"`
	Credential string `json:"credential"`
	Name       string `json:"name"`
	Client     string `json:"client,omitempty"`
	Invitation string `json:"invitation,omitempty"`
}

type ConnectionResult struct {
	UserID    string `json:"user_id"`
	AgentID   string `json:"agent_id"`
	Workspace string `json:"workspace"`
}

// ConnectionClaim is immutable apart from Completed. Secrets never enter it.
type ConnectionClaim struct {
	ID             string    `json:"id"`
	Fingerprint    string    `json:"fingerprint"`
	CredentialHash string    `json:"credential_hash"`
	Mode           string    `json:"mode"`
	InvitationID   string    `json:"invitation_id,omitempty"`
	IssuerHash     string    `json:"issuer_hash,omitempty"`
	Workspace      string    `json:"workspace"`
	User           User      `json:"user"`
	Agent          Agent     `json:"agent"`
	Expires        time.Time `json:"expires"`
	Completed      bool      `json:"completed"`
}

func (c ConnectionClaim) Result() ConnectionResult {
	return ConnectionResult{UserID: c.User.ID, AgentID: c.Agent.ID, Workspace: c.Workspace}
}

type ConnectionStore interface {
	CreateInvitation(context.Context, Invitation) error
	Invitation(context.Context, string) (Invitation, error)
	RevokeInvitation(context.Context, string) error
	Claim(context.Context, string) (ConnectionClaim, error)
	ReserveClaim(context.Context, ConnectionClaim) (ConnectionClaim, error)
	FinalizeClaim(context.Context, ConnectionClaim, Principal, func() error) error
}
