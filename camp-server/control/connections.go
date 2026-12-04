package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
)

const connectionSchema = `
CREATE TABLE invitations(id TEXT PRIMARY KEY, record TEXT NOT NULL, claim_id TEXT NOT NULL DEFAULT '', revoked INTEGER NOT NULL DEFAULT 0, expires_at TEXT NOT NULL);
CREATE TABLE connection_claims(id TEXT PRIMARY KEY, record TEXT NOT NULL);
`

func (s *Store) connectionTable(name string) string {
	if s.db.Driver == "postgres" {
		return "camp_control." + name
	}
	return name
}
func (s *Store) connectionLock() string {
	if s.db.Driver == "postgres" {
		return " FOR UPDATE"
	}
	return ""
}

func (s *Store) CreateInvitation(ctx context.Context, inv camp.Invitation) error {
	raw, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, "INSERT INTO "+s.connectionTable("invitations")+"(id,record,expires_at) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", inv.ID, string(raw), inv.Expires.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return affected(res, camp.ErrConflict)
}
func (s *Store) Invitation(ctx context.Context, id string) (camp.Invitation, error) {
	return s.readInvitation(ctx, s.db.DB, id, false)
}

type connectionQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) readInvitation(ctx context.Context, q connectionQuery, id string, lock bool) (camp.Invitation, error) {
	var inv camp.Invitation
	var raw, expiry string
	var revoked int
	query := "SELECT record,revoked,expires_at FROM " + s.connectionTable("invitations") + " WHERE id=$1"
	if lock {
		query += s.connectionLock()
	}
	err := q.QueryRowContext(ctx, query, id).Scan(&raw, &revoked, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return inv, camp.ErrNotFound
	}
	if err != nil {
		return inv, err
	}
	if err = json.Unmarshal([]byte(raw), &inv); err != nil {
		return inv, err
	}
	inv.Revoked = revoked != 0
	inv.Expires, err = time.Parse(time.RFC3339Nano, expiry)
	return inv, err
}
func (s *Store) RevokeInvitation(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE "+s.connectionTable("invitations")+" SET revoked=1 WHERE id=$1", id)
	if err != nil {
		return err
	}
	return affected(res, camp.ErrNotFound)
}
func (s *Store) Claim(ctx context.Context, id string) (camp.ConnectionClaim, error) {
	return s.readClaim(ctx, s.db.DB, id, false)
}
func (s *Store) readClaim(ctx context.Context, q connectionQuery, id string, lock bool) (camp.ConnectionClaim, error) {
	var c camp.ConnectionClaim
	var raw string
	query := "SELECT record FROM " + s.connectionTable("connection_claims") + " WHERE id=$1"
	if lock {
		query += s.connectionLock()
	}
	err := q.QueryRowContext(ctx, query, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, camp.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal([]byte(raw), &c)
	return c, err
}

// All mutable control-plane prerequisites are locked through the transaction.
// Workspace grants are deliberately outside this transaction and still use CAS.
type connectionTx struct {
	*Store
	tx *sql.Tx
}

func (t connectionTx) record(ctx context.Context, table, column, id string, dst any) error {
	var raw string
	err := t.tx.QueryRowContext(ctx, "SELECT "+column+" FROM "+t.connectionTable(table)+" WHERE "+map[string]string{"principals": "hash", "users": "id", "agents": "id"}[table]+"=$1"+t.connectionLock(), id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return camp.ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dst)
}
func (t connectionTx) Principal(ctx context.Context, id string) (camp.Principal, error) {
	var p camp.Principal
	err := t.record(ctx, "principals", "principal", id, &p)
	return p, err
}
func (t connectionTx) User(ctx context.Context, id string) (camp.User, error) {
	var u camp.User
	err := t.record(ctx, "users", "record", id, &u)
	return u, err
}
func (t connectionTx) Agent(ctx context.Context, id string) (camp.Agent, error) {
	var a camp.Agent
	err := t.record(ctx, "agents", "record", id, &a)
	return a, err
}
func (t connectionTx) authority(ctx context.Context, c camp.ConnectionClaim) error {
	u, err := t.User(ctx, c.User.ID)
	if err != nil || u.Disabled {
		return camp.ErrDenied
	}
	if c.IssuerHash != "" {
		auth := camp.Auth{Principals: t, Identities: t}
		p, err := auth.Current(ctx, camp.Principal{TokenHash: c.IssuerHash})
		if err != nil || p.Role != "admin" || !(slices.Contains(p.Spaces, "*") || slices.Contains(p.Spaces, c.Workspace)) {
			return camp.ErrDenied
		}
		for _, scope := range []string{"read", "write", "propose"} {
			if !slices.Contains(p.Scopes, "*") && !slices.Contains(p.Scopes, scope) {
				return camp.ErrDenied
			}
		}
	}
	return nil
}
func (s *Store) claimInvitation(ctx context.Context, tx *sql.Tx, c camp.ConnectionClaim) (camp.Invitation, error) {
	if c.InvitationID == "" {
		return camp.Invitation{}, nil
	}
	inv, err := s.readInvitation(ctx, tx, c.InvitationID, true)
	if err != nil || inv.Revoked || inv.OwnerID != c.User.ID || inv.Workspace != c.Workspace || inv.IssuerHash != c.IssuerHash {
		return inv, camp.ErrDenied
	}
	return inv, nil
}
func (s *Store) ReserveClaim(ctx context.Context, c camp.ConnectionClaim) (camp.ConnectionClaim, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	inv, err := s.claimInvitation(ctx, tx, c)
	if err != nil {
		return c, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO "+s.connectionTable("connection_claims")+"(id,record) VALUES($1,$2) ON CONFLICT DO NOTHING", c.ID, string(raw))
	if err != nil {
		return c, err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return c, err
	}
	saved, err := s.readClaim(ctx, tx, c.ID, true)
	if err != nil {
		return c, err
	}
	if saved.Fingerprint != c.Fingerprint || saved.CredentialHash != c.CredentialHash || saved.Mode != c.Mode || saved.InvitationID != c.InvitationID || saved.IssuerHash != c.IssuerHash {
		return c, camp.ErrConflict
	}
	c = saved
	if !c.Completed && (!time.Now().Before(c.Expires) || (c.InvitationID != "" && !time.Now().Before(inv.Expires))) {
		return c, camp.ErrDenied
	}
	if inserted != 0 {
		if c.Mode == "open" {
			userRaw, _ := json.Marshal(c.User)
			_, err = tx.ExecContext(ctx, "INSERT INTO "+s.connectionTable("users")+"(id,record,created_at) VALUES($1,$2,$3)", c.User.ID, string(userRaw), c.User.CreatedAt.UTC().Format(time.RFC3339))
			if err != nil {
				return c, err
			}
		}
		if err = (connectionTx{s, tx}).authority(ctx, c); err != nil {
			return c, err
		}
		agentRaw, _ := json.Marshal(c.Agent)
		_, err = tx.ExecContext(ctx, "INSERT INTO "+s.connectionTable("agents")+"(id,owner_user_id,record,created_at,status) VALUES($1,$2,$3,$4,$5)", c.Agent.ID, c.Agent.OwnerUserID, string(agentRaw), c.Agent.CreatedAt.UTC().Format(time.RFC3339), camp.AgentPending)
		if err != nil {
			return c, err
		}
	}
	if c.InvitationID != "" {
		res, err = tx.ExecContext(ctx, "UPDATE "+s.connectionTable("invitations")+" SET claim_id=$1 WHERE id=$2 AND (claim_id='' OR claim_id=$1) AND revoked=0", c.ID, c.InvitationID)
		if err != nil {
			return c, err
		}
		if err = affected(res, camp.ErrConflict); err != nil {
			return c, err
		}
	}
	if err = tx.Commit(); err != nil {
		return c, err
	}
	return c, nil
}
func (s *Store) FinalizeClaim(ctx context.Context, c camp.ConnectionClaim, p camp.Principal, checkAdmission func() error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	inv, err := s.claimInvitation(ctx, tx, c)
	if err != nil {
		return err
	}
	saved, err := s.readClaim(ctx, tx, c.ID, true)
	if err != nil {
		return err
	}
	if saved.Fingerprint != c.Fingerprint || saved.CredentialHash != p.TokenHash || saved.Agent.ID != p.AgentID || p.Subject != p.AgentID || p.ParentHash != saved.IssuerHash {
		return camp.ErrConflict
	}
	c = saved
	ct := connectionTx{s, tx}
	if err = ct.authority(ctx, c); err != nil {
		return err
	}
	if c.Completed {
		auth := camp.Auth{Principals: ct, Identities: ct}
		_, err = auth.Current(ctx, camp.Principal{TokenHash: c.CredentialHash})
		return err
	}
	if checkAdmission != nil {
		if err = checkAdmission(); err != nil {
			return err
		}
	}
	if c.IssuerHash != "" {
		issuer, e := ct.Principal(ctx, c.IssuerHash)
		if e != nil {
			return e
		}
		if p.Expires.After(issuer.Expires) {
			p.Expires = issuer.Expires
		}
	}
	if !time.Now().Before(c.Expires) || (c.InvitationID != "" && !time.Now().Before(inv.Expires)) {
		return camp.ErrDenied
	}
	agent, err := ct.Agent(ctx, c.Agent.ID)
	if err != nil || agent.Status != camp.AgentPending {
		return camp.ErrDenied
	}
	raw, _ := json.Marshal(p)
	res, err := tx.ExecContext(ctx, "INSERT INTO "+s.connectionTable("principals")+"(hash,principal) VALUES($1,$2) ON CONFLICT DO NOTHING", p.TokenHash, string(raw))
	if err != nil {
		return err
	}
	if err = affected(res, camp.ErrConflict); err != nil {
		return err
	}
	agent.Status = camp.AgentActive
	raw, _ = json.Marshal(agent)
	_, err = tx.ExecContext(ctx, "UPDATE "+s.connectionTable("agents")+" SET record=$1,status=$2 WHERE id=$3", string(raw), agent.Status, agent.ID)
	if err != nil {
		return err
	}
	c.Completed = true
	raw, _ = json.Marshal(c)
	_, err = tx.ExecContext(ctx, "UPDATE "+s.connectionTable("connection_claims")+" SET record=$1 WHERE id=$2", string(raw), c.ID)
	if err != nil {
		return err
	}
	return tx.Commit()
}
