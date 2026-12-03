package workspace

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/denisqq/agent-camp/internal/config"
)

var profileSegment = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func validProfile(s string) bool { return profileSegment.MatchString(s) }

var segment = regexp.MustCompile(`^[a-z0-9-]{1,80}$`)

func validSegment(s string) bool { return segment.MatchString(s) }
func decodeStrict(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return ErrInvalid
	}
	return nil
}
func (b Binding) Validate() error {
	if b.Version != 1 || !validSegment(b.ServerID) || !validSegment(b.RepoID) || b.SpaceID == "" || (b.RootDocumentID == "" && b.RootPath != "/") || !strings.HasPrefix(b.RootPath, "/") || path.Clean(b.RootPath) != b.RootPath {
		return ErrInvalid
	}
	return nil
}
func LoadBinding(repo string) (Binding, error) {
	data, err := os.ReadFile(filepath.Join(repo, ".camp", "workspace.json"))
	if os.IsNotExist(err) {
		return Binding{}, nil
	}
	if err != nil {
		return Binding{}, ErrInvalid
	}
	var b Binding
	if decodeStrict(data, &b) != nil {
		return b, ErrInvalid
	}
	return b, b.Validate()
}
func localPath(b Binding) string {
	return filepath.Join(config.ClientDir(), "workspace", "bindings", b.ServerID, b.RepoID+".json")
}
func LoadLocal(b Binding) (LocalBinding, error) {
	var l LocalBinding
	if b.Validate() != nil {
		return l, ErrInvalid
	}
	data, err := os.ReadFile(localPath(b))
	if err != nil {
		return l, ErrInvalid
	}
	if decodeStrict(data, &l) != nil || !validProfile(l.Profile) || !filepath.IsAbs(l.Launcher) {
		return l, ErrInvalid
	}
	return l, nil
}
func privateWrite(filename string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(filename), ".workspace-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filename)
}
func SaveBinding(repo string, b Binding, l LocalBinding) error {
	if b.Validate() != nil || !validProfile(l.Profile) || !filepath.IsAbs(l.Launcher) {
		return ErrInvalid
	}
	private, _ := json.MarshalIndent(l, "", "  ")
	if err := privateWrite(localPath(b), private); err != nil {
		return ErrInvalid
	}
	if err := privateWrite(filepath.Join(config.ClientDir(), "workspace", "launcher"), []byte(l.Launcher+"\n")); err != nil {
		return ErrInvalid
	}
	public, _ := json.MarshalIndent(b, "", "  ")
	if err := privateWrite(filepath.Join(repo, ".camp", "workspace.json"), public); err != nil {
		return ErrInvalid
	}
	return nil
}
