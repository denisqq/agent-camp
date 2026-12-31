package connection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

var (
	ErrPendingInvitation = errors.New("a different invitation is pending; resume it or use --reset-pending")
	// Keep identical legacy text for name conflicts while letting the CLI
	// distinguish whether the saved request already includes an invitation.
	ErrPendingInvitationName = errors.New("pending attempt uses a different agent name; resume it or use --reset-pending")
	ErrPendingName           = errors.New("pending attempt uses a different agent name; resume it or use --reset-pending")
)

var validIdentifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func validProfileName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 240 && !strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, unicode.IsControl) < 0
}

type Options struct {
	Server, Profile, AgentName, Launcher, AdmissionToken, Invitation, ConfigDir string
	// Client is the client type key (for example "codex") recorded with the
	// device identity when a new claim is created. It is metadata only: the
	// server stores it on the agent so installs can be told apart by client.
	Client              string
	Local, ResetPending bool
	Transport           Transport
	saveProfile         func(profiles.Profile) error
}

func profileName(server string) string {
	u, _ := url.Parse(server)
	name := regexp.MustCompile(`[^A-Za-z0-9_-]`).ReplaceAllString(u.Host, "-")
	if len(name) > 64 {
		name = name[:48]
		h := sha256.Sum256([]byte(server))
		name += "-" + hex.EncodeToString(h[:6])
	}
	return name
}

// Resolve selects a profile without network calls or filesystem writes.
func Resolve(server, name, dir string, local bool) (profiles.Profile, error) {
	if dir == "" {
		dir = config.ClientDir()
	}
	store := profiles.Store{Dir: filepath.Join(dir, "profiles")}
	if name != "" && !validProfileName(name) {
		return profiles.Profile{}, fmt.Errorf("invalid profile name")
	}
	if server == "" {
		if name == "" {
			name = "local"
		}
		p, err := store.Load(name)
		if err != nil {
			return p, fmt.Errorf("no usable saved Camp profile %q; use camp setup or connect --server URL: %w", name, err)
		}
		if p.Name != name {
			return profiles.Profile{}, fmt.Errorf("saved profile name does not match its file")
		}
		p.ServerURL, err = NormalizeServer(p.ServerURL)
		if err != nil {
			return profiles.Profile{}, err
		}
		return p, nil
	}
	normalized, err := NormalizeServer(server)
	if err != nil {
		return profiles.Profile{}, err
	}
	server = normalized
	if local && name == "" {
		name = "local"
	}
	if name == "" {
		names, err := store.List()
		if err != nil {
			return profiles.Profile{}, err
		}
		for _, candidate := range names {
			p, err := store.Load(candidate)
			if err != nil {
				continue
			}
			if p.Name != candidate || !validProfileName(p.Name) {
				return profiles.Profile{}, fmt.Errorf("invalid saved profile identity")
			}
			endpoint, e := NormalizeServer(p.ServerURL)
			if e == nil && endpoint == server {
				if name != "" {
					return profiles.Profile{}, fmt.Errorf("several profiles match this Camp; choose --profile")
				}
				name = p.Name
			}
		}
		if name == "" {
			name = profileName(server)
		}
	}
	if p, err := store.Load(name); err == nil {
		if p.Name != name {
			return profiles.Profile{}, fmt.Errorf("saved profile name does not match its file")
		}
		endpoint, e := NormalizeServer(p.ServerURL)
		if e != nil || endpoint != server {
			return p, fmt.Errorf("profile %q belongs to another server; choose a different --profile", name)
		}
		p.ServerURL = server
		return p, nil
	} else if !os.IsNotExist(err) {
		return profiles.Profile{}, err
	}
	return profiles.Profile{Name: name, ServerURL: server}, nil
}

func Connect(ctx context.Context, o Options) (profiles.Profile, error) {
	if o.AgentName != "" {
		o.AgentName = strings.TrimSpace(o.AgentName)
		if o.AgentName == "" || len(o.AgentName) > 64 {
			return profiles.Profile{}, fmt.Errorf("agent name must contain 1 to 64 bytes")
		}
	}
	if o.ConfigDir == "" {
		o.ConfigDir = config.ClientDir()
	}
	if o.Transport == nil {
		o.Transport = HTTP{}
	}
	release, err := lock(ctx, o.ConfigDir)
	if err != nil {
		return profiles.Profile{}, err
	}
	defer release()
	p, err := Resolve(o.Server, o.Profile, o.ConfigDir, o.Local)
	if err != nil {
		return p, err
	}
	if err = SecureServer(p.ServerURL); err != nil {
		return p, err
	}
	creds := credstore.Store{Dir: filepath.Join(o.ConfigDir, "credentials")}
	hash := sha256.Sum256([]byte(p.ServerURL + "\n" + p.Name))
	pendingPath := filepath.Join(o.ConfigDir, "profiles", "connection-"+hex.EncodeToString(hash[:12])+".json")
	if o.ResetPending {
		if err = os.Remove(pendingPath); err != nil && !os.IsNotExist(err) {
			return p, err
		}
	}
	var attempt pending
	if raw, e := os.ReadFile(pendingPath); e == nil {
		if json.Unmarshal(raw, &attempt) != nil || attempt.Server != p.ServerURL || attempt.Profile != p.Name || attempt.Request.Credential == "" {
			return p, fmt.Errorf("invalid private pending connection; inspect it before resetting")
		}
	} else if !os.IsNotExist(e) {
		return p, e
	}
	if attempt.Request.ClaimID == "" && p.CredentialRef != "" && o.Invitation == "" {
		token, e := creds.Load(p.CredentialRef)
		if e != nil {
			return p, fmt.Errorf("saved credential unavailable; provide an invitation explicitly to replace access")
		}
		if e = o.Transport.Verify(ctx, p.ServerURL, token); e != nil {
			return p, fmt.Errorf("saved credential rejected; provide an invitation explicitly to replace access: %w", e)
		}
		p.Launcher = o.Launcher
		if err = persist(o, p); err != nil {
			return p, err
		}
		return p, nil
	}
	if attempt.Request.ClaimID == "" {
		claimID, e := randomSecret()
		if e != nil {
			return p, e
		}
		credential, e := randomSecret()
		if e != nil {
			return p, e
		}
		name := o.AgentName
		if name == "" {
			name, _ = os.Hostname()
			if name == "" {
				name = "agent"
			}
			if len(name) > 64 {
				name = name[:64]
			}
		}
		attempt = pending{Server: p.ServerURL, Profile: p.Name, AdmissionToken: o.AdmissionToken, Request: Request{ClaimID: claimID, Credential: credential, Name: name, Client: o.Client, Invitation: o.Invitation}}
	} else {
		if o.AgentName != "" && o.AgentName != attempt.Request.Name {
			if attempt.Request.Invitation != "" {
				return p, ErrPendingInvitationName
			}
			return p, ErrPendingName
		}
		if o.Invitation != "" && o.Invitation != attempt.Request.Invitation {
			if !attempt.InvitationRequired {
				return p, ErrPendingInvitation
			}
			attempt.Request.Invitation = o.Invitation
			attempt.InvitationRequired = false
		}
	}
	if err = writePrivate(pendingPath, attempt); err != nil {
		return p, err
	}
	result, err := o.Transport.Provision(ctx, p.ServerURL, attempt.AdmissionToken, attempt.Request)
	if err == ErrInvitationRequired {
		attempt.InvitationRequired = true
		if e := writePrivate(pendingPath, attempt); e != nil {
			return p, e
		}
		return p, err
	}
	if err != nil {
		return p, err
	}
	if !validIdentifier.MatchString(result.UserID) || !validIdentifier.MatchString(result.AgentID) || !validIdentifier.MatchString(result.Workspace) {
		return p, fmt.Errorf("invalid Camp identity response; pending attempt is preserved")
	}
	if err = o.Transport.Verify(ctx, p.ServerURL, attempt.Request.Credential); err != nil {
		return p, fmt.Errorf("new credential could not be verified; rerun to resume: %w", err)
	}
	p.UserID, p.AgentID, p.Workspace, p.Launcher = result.UserID, result.AgentID, result.Workspace, o.Launcher
	p.CredentialRef = "agent-" + result.AgentID
	if err = creds.Save(p.CredentialRef, attempt.Request.Credential); err != nil {
		return p, err
	}
	if err = persist(o, p); err != nil {
		return p, err
	}
	_ = os.Remove(pendingPath)
	return p, nil
}
func persist(o Options, p profiles.Profile) error {
	if o.saveProfile != nil {
		return o.saveProfile(p)
	}
	return (profiles.Store{Dir: filepath.Join(o.ConfigDir, "profiles")}).Save(p)
}

// PersistRegistration is shared by the low-level legacy register command.
func PersistRegistration(dir string, p profiles.Profile, token string) error {
	if dir == "" {
		dir = config.ClientDir()
	}
	if err := (credstore.Store{Dir: filepath.Join(dir, "credentials")}).Save(p.CredentialRef, token); err != nil {
		return err
	}
	return (profiles.Store{Dir: filepath.Join(dir, "profiles")}).Save(p)
}
