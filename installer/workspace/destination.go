package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisqq/agent-camp/internal/config"
)

// A workflow choice is private to this device. A copied progress file cannot
// select a new account or silently redirect subsequent checkpoints.
type Destination struct {
	Binding   Binding
	Profile   string
	ServerURL string `json:",omitempty"`
	Repo      string
	Plan      string
}

// A fresh ledger gets a fresh key even when Superpowers reuses its scratch path.
func destinationFile(ledger string, create bool) (string, error) {
	if ledger == "" {
		return "", ErrInvalid
	}
	if !create {
		if _, err := os.Stat(ledger); errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
	}
	var id string
	err := withLedger(ledger, create, func(f *os.File) error {
		st, err := readLedger(f)
		if err != nil {
			return err
		}
		id = st.DestinationKey
		if id != "" || !create {
			return nil
		}
		var key [16]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		id = hex.EncodeToString(key[:])
		if _, err := fmt.Fprintf(f, "\n%s%s\n", destinationPrefix, id); err != nil {
			return err
		}
		return f.Sync()
	})
	if err != nil || id == "" {
		return "", err
	}
	abs, err := canonical(ledger)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(abs + "\x00" + id))
	return filepath.Join(config.ClientDir(), "workspace", "destinations", hex.EncodeToString(key[:])+".json"), nil
}

func WorkflowDestination(ledger, repo, plan string) (Destination, bool, error) {
	var d Destination
	p, err := destinationFile(ledger, false)
	if err != nil || p == "" {
		return d, false, err
	}
	body, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return d, false, ErrUnavailable
	}
	if err != nil || decodeStrict(body, &d) != nil || d.Binding.Validate() != nil || !d.Binding.Enabled || !ValidProfile(d.Profile) {
		return d, false, ErrInvalid
	}
	r, err := canonical(repo)
	if err != nil || d.Repo != r {
		return d, false, ErrConflict
	}
	if plan != "" {
		p, err := canonical(plan)
		if err != nil || p != d.Plan {
			return d, false, ErrConflict
		}
	}
	return d, true, nil
}

func SaveWorkflowDestination(ledger string, d Destination, launcher string) error {
	if ledger == "" || d.Binding.Validate() != nil || !d.Binding.Enabled || !ValidProfile(d.Profile) || !filepath.IsAbs(launcher) {
		return ErrInvalid
	}
	var err error
	d.Repo, err = canonical(d.Repo)
	if err != nil {
		return err
	}
	d.Plan, err = canonical(d.Plan)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(ledger), 0700); err != nil {
		return err
	}
	path, err := destinationFile(ledger, true)
	if err != nil {
		return err
	}
	if err := privateWrite(filepath.Join(config.ClientDir(), "workspace", "launcher"), []byte(launcher+"\n")); err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".choice-*")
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
	if err = os.Link(f.Name(), path); !errors.Is(err, os.ErrExist) {
		return err
	}
	old, _, err := WorkflowDestination(ledger, d.Repo, d.Plan)
	if err != nil || old != d {
		return ErrConflict
	}
	return nil
}
