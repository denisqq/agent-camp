package campcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/installer/connection"
)

func TestSetupNonInteractiveInvitation(t *testing.T) {
	for _, entry := range []string{"setup --clients codex", "client setup codex"} {
		for _, flag := range []string{"--non-interactive", "--non-interactive=true", "--non-interactive=false", ""} {
			for _, jsonOut := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/flag=%s/json=%t", entry, flag, jsonOut), func(t *testing.T) {
					checkSetupInvitation(t, entry, flag, jsonOut)
				})
			}
		}
	}
}

func checkSetupInvitation(t *testing.T, entry, flag string, jsonOut bool) {
	adapterCLIHome(t)
	const code = "test-invitation"
	var calls atomic.Int32
	var mu sync.Mutex
	var claim string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request connection.Request
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&request) != nil || request.ClaimID == "" {
			t.Error("expected a registration request with a claim")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if calls.Add(1) == 1 {
			claim = request.ClaimID
			if request.Invitation != "" {
				t.Error("unexpected invitation")
			}
		} else if request.ClaimID != claim || request.Invitation != code {
			t.Error("retry must add the explicit invitation to the same claim")
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":"invitation_required"}`)
	}))
	defer server.Close()

	run := func(in io.Reader, explicit, wantPrompt bool, wantErr string) {
		t.Helper()
		args := append(strings.Fields(entry), "--server", server.URL, "--profile", "work")
		if flag != "" {
			args = append(args, flag)
		}
		if jsonOut {
			args = append(args, "--json")
		}
		if explicit {
			args = append(args, "--invite-stdin")
		}
		cmd := NewRoot()
		var stdout, stderr bytes.Buffer
		cmd.SetArgs(args)
		cmd.SetIn(in)
		cmd.SetOut(&stdout)
		cmd.SetErr(&stderr)
		err := cmd.Execute()
		if err == nil || err.Error() != wantErr || stdout.Len() != 0 || strings.Contains(stderr.String(), code) {
			t.Error("unexpected setup error or output")
		}
		if strings.Contains(stderr.String(), "Invitation code:") != wantPrompt {
			t.Errorf("want prompt=%t", wantPrompt)
		}
	}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	if flag == "" || flag == "--non-interactive=false" {
		run(devNull, false, true, "a single invitation code is required")
	} else {
		run(devNull, false, false, "this Camp requires an invitation; use --invite-stdin")
	}
	if calls.Load() != 1 {
		t.Fatal("expected a single initial request")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	_, err = io.WriteString(writer, code+"\n")
	writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	run(reader, true, false, "invitation was rejected; request a valid code")
	if calls.Load() != 2 {
		t.Fatal("expected one explicit retry")
	}
}
