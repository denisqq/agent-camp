package campcli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
)

var errDoctorReported = errors.New("write check did not pass for every profile")
var doctorReadDir = os.ReadDir

func doctorWriteReports(ctx context.Context, dir, credDir, profile string, explicit bool) ([]report, bool) {
	unavailable := func(detail string) ([]report, bool) {
		return []report{{Profile: profile, State: "configured", WriteStatus: "not_attempted", Detail: detail}}, false
	}
	if explicit && profile == "" {
		return unavailable("Specify a nonempty profile name.")
	}
	entries, err := doctorReadDir(dir)
	if err != nil {
		return unavailable("Could not list all profiles. Check the profile directory or run camp register.")
	}
	var reports []report
	passed := true
	for _, entry := range entries {
		file := entry.Name()
		if !strings.HasPrefix(file, "profile-") || !strings.HasSuffix(file, ".json") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(file, "profile-"), ".json")
		if explicit && name != profile {
			continue
		}
		r := doctorWriteReport(ctx, dir, credDir, file, name)
		reports = append(reports, r)
		if r.WriteStatus != "passed" {
			passed = false
		}
	}
	if len(reports) == 0 {
		return unavailable("No matching saved profile. Check the name or run camp register.")
	}
	return reports, passed
}

// Read each file once. Restrict lookups to its store even through symlinks.
func doctorFile(dir, file string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(file)
}

func doctorWriteReport(ctx context.Context, dir, credDir, file, name string) report {
	r := report{Profile: name, State: "configured", WriteStatus: "not_attempted", Detail: "Check the saved profile and server address or register again."}
	raw, err := doctorFile(dir, file)
	if err != nil {
		return r
	}
	var p profiles.Profile
	if _, err := doctorObject(raw, "name", "server_url", "workspace", "user_id", "agent_id", "credential_ref", "launcher"); err != nil || json.Unmarshal(raw, &p) != nil || p.Validate() != nil || p.Name != name {
		return r
	}
	server, err := connection.NormalizeServer(p.ServerURL)
	if err != nil || connection.SecureServer(server) != nil || strings.ContainsAny(p.ServerURL, "?#") {
		return r
	}
	r.Server = server
	r.hint = clients.CodexConfigured(p)
	r.Detail = "Check the profile credential or register again."
	ref := p.CredentialRef
	if !filepath.IsLocal(ref) || ref == "." || strings.ContainsAny(ref, "/\\:") {
		return r
	}
	raw, err = doctorFile(credDir, ref+".json")
	if err != nil {
		return r
	}
	credential, err := doctorObject(raw, "token")
	if err != nil || len(credential) != 1 {
		return r
	}
	token := doctorString(credential["token"])
	if token == "" {
		return r
	}
	out := probeProfile(ctx, p, token, rand.Reader)
	if out.IdentityOK {
		r.AgentID = p.AgentID
	}
	r.State, r.Detail, r.WriteStatus = out.State, out.Detail, out.Status
	r.Workspace, r.ChangeID, r.ProbePath = out.Workspace, out.ChangeID, out.Path
	return r
}
