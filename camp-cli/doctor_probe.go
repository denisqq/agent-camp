package campcli

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
)

type probeOutcome struct {
	State, Status, Workspace, ChangeID, Path, Detail string
	IdentityOK                                       bool
}

var doctorSafeID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func doctorProbePath(id string) string { return "/doctor/installation-check-" + id }

type doctorHTTP struct {
	base, token string
}

// A redirect could transfer a probe to a different target. Only accept one
// complete response from the original server and never display its body.
func (d doctorHTTP) request(ctx context.Context, path string, payload map[string]string) ([]byte, int) {
	method, timeout := http.MethodGet, 10*time.Second
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0
		}
		body = bytes.NewReader(raw)
		method, timeout = http.MethodPost, 60*time.Second
	}
	req, err := http.NewRequestWithContext(ctx, method, d.base+path, body)
	if err != nil {
		return nil, 0
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, resp.StatusCode
	}
	return raw, resp.StatusCode
}

func probeProfile(ctx context.Context, p profiles.Profile, token string, entropy io.Reader) probeOutcome {
	out := probeOutcome{State: "configured", Status: "not_attempted", Detail: "Check the saved server, workspace and agent registration before testing writes."}
	base, err := connection.NormalizeServer(p.ServerURL)
	if p.Validate() != nil || err != nil || connection.SecureServer(base) != nil ||
		strings.ContainsAny(p.ServerURL, "?#") || !doctorSafeID.MatchString(p.Workspace) ||
		strings.TrimSpace(p.AgentID) == "" || strings.TrimSpace(p.UserID) == "" || strings.TrimSpace(token) == "" {
		return out
	}
	client := doctorHTTP{base: base, token: token}
	raw, status := client.request(ctx, "/v1/identity", nil)
	if status != http.StatusOK {
		out.State = "unreachable"
		out.Detail = "Check the server address and connection."
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			out.State = "reachable+unauthorized"
			out.Detail = "Check the profile credential and registration."
		}
		return out
	}
	out.State = "reachable+authorized"
	if !matchesDoctorIdentity(raw, p.AgentID, p.UserID) {
		out.Detail = "Could not verify the registered agent and owner. Check the profile and registration."
		return out
	}
	out.IdentityOK = true
	raw, _ = client.request(ctx, "/v1/sessions/start", map[string]string{"primary_space": p.Workspace})
	session := doctorSessionID(raw, p.Workspace)
	if session == "" {
		out.Detail = "Could not verify the workspace or probe support. Check access and update the server and runner."
		return out
	}
	out.Workspace = p.Workspace
	var nonce [16]byte
	if _, err := io.ReadFull(entropy, nonce[:]); err != nil {
		out.Detail = "Could not generate a probe ID. Check system randomness."
		return out
	}
	id := hex.EncodeToString(nonce[:])
	raw, _ = client.request(ctx, "/v1/sessions/"+session+"/run", map[string]string{
		"operation_id": "doctor-" + id,
		"code":         "from camp_sdk import camp\ncamp.doctor_probe(\"" + id + "\")",
	})
	out.Status, out.ChangeID = classifyProbe(raw, id, p.Workspace)
	switch out.Status {
	case "passed":
		out.Path = doctorProbePath(id)
		out.Detail = "write/read check passed. The deleted probe remains in history."
	case "failed":
		out.Detail = "Write check refused. Check read and write access and workspace history."
	default:
		out.Detail = "Write outcome unknown. Check history at " + doctorProbePath(id) + " before any retry. Verify server and runner compatibility."
	}
	return out
}
