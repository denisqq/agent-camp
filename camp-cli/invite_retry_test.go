package campcli

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/connection"
)

func TestInviteRetryGuidance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":"private-response"}`)
	}))
	defer server.Close()
	for _, entry := range []string{"connect", "client connect", "client setup", "setup"} {
		for _, jsonOut := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%t", entry, jsonOut), func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("CODEX_HOME", "")
				t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
				run := func(name, code string) string {
					t.Helper()
					args := append(strings.Fields(entry), "codex", "--agent-name", name)
					if entry == "setup" {
						args = []string{"setup", "--clients", "codex", "--name", name, "--non-interactive", "--service=false"}
					}
					args = append(args, "--server", server.URL, "--profile", "work")
					if jsonOut {
						args = append(args, "--json")
					}
					if code != "" {
						args = append(args, "--invite-stdin")
					}
					var out, diag bytes.Buffer
					cmd := NewRoot()
					cmd.SetOut(&out)
					cmd.SetErr(&diag)
					cmd.SetIn(strings.NewReader(code + "\n"))
					cmd.SetArgs(args)
					err := cmd.Execute()
					if err == nil || out.Len() != 0 || strings.Contains(diag.String()+out.String()+err.Error(), "private-") {
						t.Fatal("expected a safe error and empty stdout")
					}
					return err.Error()
				}
				for _, step := range []struct{ name, code, reason string }{
					{"private-first", "private-invite", "HTTP 403"},
					{"private-first", "", "HTTP 403"},
					{"private-first", "private-other", "different invitation"},
					{"private-changed", "", "different agent name"},
				} {
					msg := run(step.name, step.code)
					if !strings.Contains(msg, step.reason) {
						t.Fatal("missing reason", step.reason)
					}
					if step.reason == "HTTP 403" && (!strings.HasPrefix(msg, connection.ErrInvitationDenied.Error()) || !strings.Contains(msg, "may already have registered") || !strings.Contains(msg, "stop and ask the owner")) {
						t.Error("missing denial warning")
					}
					resume, reset := strings.Index(msg, "Omit --invite-stdin"), strings.Index(msg, "Only to abandon")
					if resume < 0 || resume >= reset || !strings.Contains(msg, "Do not repeat --reset-pending") || !strings.Contains(msg, "switch this profile") || !strings.Contains(msg, "camp connect") || !strings.Contains(msg, "does not revoke") {
						t.Error("missing recovery guidance", step.reason)
					}
					if strings.Contains(msg, "camp setup --reset-pending") || strings.Contains(msg, "--agent-name") != (entry == "setup") {
						t.Error("wrong setup guidance")
					}
				}
			})
		}
	}
	for _, err := range []error{nil, connection.ErrInvitationRequired, errors.New(connection.ErrInvitationDenied.Error()), errors.New("preflight failed"), errors.New("install failed")} {
		if inviteRetryError(err, false) != err || inviteRetryError(err, true) != err {
			t.Error("unrelated result changed")
		}
	}
}

func TestInviteRetryGuidanceBeforeInvitation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	t.Setenv("CODEX_HOME", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":"invitation_required"}`)
	}))
	defer server.Close()
	run := func(name string) string {
		cmd := NewRoot()
		cmd.SetIn(strings.NewReader(""))
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs([]string{"setup", "--server", server.URL, "--clients", "codex", "--non-interactive", "--name", name})
		err := cmd.Execute()
		if err == nil {
			t.Fatal("expected a pending attempt")
		}
		return err.Error()
	}
	if msg := run("original"); !strings.Contains(msg, "--invite-stdin") || strings.Contains(msg, "--reset-pending") {
		t.Fatal("missing invitation prompt")
	}
	if msg := run("changed"); !strings.Contains(msg, "different agent name") || strings.Contains(msg, "--reset-pending") || strings.Contains(msg, "Omit --invite-stdin") {
		t.Fatal("wrong advice before supplying an invitation")
	}
}

func TestInviteRetryGuidanceWithoutClients(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	for _, entry := range []string{"setup", "client setup"} {
		t.Run(entry, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
			cmd := NewRoot()
			cmd.SetIn(strings.NewReader("private-code\n"))
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs(append(strings.Fields(entry), "--server", server.URL, "--non-interactive", "--invite-stdin"))
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), "camp connect generic") {
				t.Fatal("no usable recovery command for a profile without clients")
			}
		})
	}
}
