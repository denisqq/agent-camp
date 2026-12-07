package workspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Client struct{ session *mcp.ClientSession }
type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}
func Open(ctx context.Context, profileName string) (*Client, error) {
	return OpenForServer(ctx, profileName, "")
}

// OpenForServer checks the bound endpoint against the same profile used to connect.
func OpenForServer(ctx context.Context, profileName, expectedServer string) (*Client, error) {
	if !ValidProfile(profileName) {
		return nil, ErrInvalid
	}
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profileName)
	if err != nil {
		return nil, ErrInvalid
	}
	if expectedServer != "" && p.ServerURL != expectedServer {
		return nil, ErrConflict
	}
	u, err := url.Parse(p.ServerURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, ErrInvalid
	}
	if p.CredentialRef != "" && !ValidProfile(p.CredentialRef) {
		return nil, ErrInvalid
	}
	token := ""
	if p.CredentialRef != "" {
		token, err = (credstore.Store{Dir: credstore.DefaultDir()}).Load(p.CredentialRef)
		if err != nil {
			return nil, ErrDenied
		}
	}
	hc := &http.Client{Timeout: 10 * time.Second, Transport: bearer{token}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	mc := mcp.NewClient(&mcp.Implementation{Name: "camp-workspace", Version: "1"}, nil)
	session, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: strings.TrimRight(p.ServerURL, "/") + "/mcp", HTTPClient: hc}, nil)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "unauthorized") || strings.Contains(message, "forbidden") {
			return nil, ErrDenied
		}
		return nil, ErrUnavailable
	}
	return &Client{session: session}, nil
}
func (c *Client) Close() error { return c.session.Close() }
func (c *Client) call(ctx context.Context, name string, args any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := c.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, ErrUnavailable
	}
	if r.IsError {
		// Classify only; never return server text, which can embed private values.
		for _, v := range r.Content {
			if t, ok := v.(*mcp.TextContent); ok {
				msg := strings.ToLower(t.Text)
				if strings.Contains(msg, "denied") || strings.Contains(msg, "unauthorized") {
					return nil, ErrDenied
				}
				if strings.Contains(msg, "conflict") {
					return nil, ErrConflict
				}
			}
		}
		return nil, ErrInvalid
	}
	var out map[string]any
	if r.StructuredContent != nil {
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			return nil, ErrInvalid
		}
		if json.Unmarshal(data, &out) != nil {
			return nil, ErrInvalid
		}
	} else {
		for _, v := range r.Content {
			if t, ok := v.(*mcp.TextContent); ok {
				if json.Unmarshal([]byte(t.Text), &out) == nil {
					break
				}
			}
		}
	}
	if out == nil {
		return nil, ErrInvalid
	}
	return out, nil
}
func (c *Client) Map(ctx context.Context, r MapRequest) (Page, error) {
	args := map[string]any{}
	if r.Space != "" {
		args["space"] = r.Space
	}
	if r.Path != "" {
		args["path"] = r.Path
	}
	if r.Cursor != "" {
		args["cursor"] = r.Cursor
	}
	return c.call(ctx, "map", args)
}
func py(v any) string { data, _ := json.Marshal(v); return string(data) }

// JSON is passed as one quoted string, then decoded by the sandbox. Caller data
// is never interpolated as executable Python.
func dataCode(v any) string {
	return "from camp_sdk import camp\nimport json\nd = json.loads(" + py(py(v)) + ")\n"
}
func (c *Client) start(ctx context.Context, space string) (string, error) {
	r, err := c.call(ctx, "start", map[string]any{"primary_space": space})
	if err != nil {
		return "", err
	}
	id, _ := r["session_id"].(string)
	if id == "" {
		return "", ErrInvalid
	}
	return id, nil
}
func (c *Client) run(ctx context.Context, session, op, code string) (map[string]any, error) {
	r, err := c.runReceipt(ctx, session, op, code)
	if err != nil {
		return nil, err
	}
	return runResult(r)
}

func (c *Client) runReceipt(ctx context.Context, session, op, code string) (map[string]any, error) {
	if len(code) > 65536 {
		return nil, ErrInvalid
	}
	return c.call(ctx, "run", map[string]any{"session_id": session, "operation_id": op, "code": code})
}

func runResult(r map[string]any) (map[string]any, error) {
	status, _ := r["status"].(string)
	if status != "completed" && status != "no_changes" {
		if status == "conflict" {
			return nil, ErrConflict
		}
		return nil, ErrInvalid
	}
	out, ok := r["result"].(map[string]any)
	if !ok {
		return nil, ErrInvalid
	}
	return out, nil
}
