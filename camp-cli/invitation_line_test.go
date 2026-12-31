package campcli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

func TestInvitationStreamBoundary(t *testing.T) {
	c := strings.Repeat("x", 200)
	for i, tc := range []struct {
		input, want string
		ok          bool
	}{
		{c + "\r\n", c, true}, {c + " \n", c, true}, {c + "  \n", "", false},
		{c + " ", c, true}, {c + "  ", "", false}, {c + "  y\n", "", false},
		{c + "x\n", "", false}, {"a b\n", "", false}, {"", "", false},
		{" \t\n", "", false}, {"abc", "abc", true}, {"abc\nnext\n", "abc", true},
	} {
		for _, r := range []io.Reader{strings.NewReader(tc.input), iotest.OneByteReader(strings.NewReader(tc.input))} {
			got, err := readInvitation(r)
			if got != tc.want || (err == nil) != tc.ok || (err != nil && strings.Contains(err.Error(), c)) {
				t.Errorf("case %d (%T): unexpected invitation result", i, r)
			}
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "invitation")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.WriteString("example"); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if got, err := readInvitation(f); err != nil || got != "example" {
		t.Error("expected code at file EOF")
	}
}

type invitationReaderFunc func([]byte) (int, error)

func (f invitationReaderFunc) Read(p []byte) (int, error) { return f(p) }

func TestInvitationStreamFailure(t *testing.T) {
	for _, data := range []string{"private", "private\n"} {
		got, err := readInvitation(invitationReaderFunc(func(p []byte) (int, error) {
			return copy(p, data), errors.New("private error")
		}))
		if got != "" || err == nil || strings.Contains(err.Error(), "private") {
			t.Error("failed read must discard data and mask the error")
		}
	}
}

func TestInvitationOpenPipe(t *testing.T) {
	for _, tc := range []struct {
		name, first, last string
		ok                bool
	}{
		{"split CRLF", "\r", "\n", true}, {"overflow", " ", " ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			c := strings.Repeat("x", 200)
			result := make(chan bool, 1)
			done := make(chan struct{})
			go func() {
				defer close(done)
				got, err := readInvitation(r)
				result <- (tc.ok && err == nil && got == c) || (!tc.ok && err != nil && got == "")
			}()
			defer func() { w.Close(); r.Close(); <-done }()
			if _, err := io.WriteString(w, c+tc.first); err != nil {
				t.Fatal(err)
			}
			select {
			case <-result:
				t.Fatal("returned before LF or overflow")
			case <-time.After(30 * time.Millisecond):
			}
			if _, err := io.WriteString(w, tc.last); err != nil {
				t.Fatal(err)
			}
			select {
			case ok := <-result:
				if !ok {
					t.Error("wrong decision at byte 202")
				}
			case <-time.After(time.Second):
				t.Fatal("waiting for byte 203")
			}
		})
	}
}

func TestInvitationTerminalBoundary(t *testing.T) {
	c := strings.Repeat("x", 200)
	for i, tc := range []struct {
		input, want string
		readErr     error
	}{
		{"abc\n", "abc", nil}, {"abc", "", nil}, {"abc\nnext\n", "", nil},
		{c + "\r\n", c, nil}, {c + " \n", c, nil}, {c + "  \n", "", nil},
		{c + "  y\n", "", nil}, {strings.Repeat("x", 4096), "", nil},
		{strings.Repeat("x", 4095) + "\n", "", nil}, {"", "", io.EOF},
		{"private\n", "", errors.New("private error")},
	} {
		calls := 0
		got, err := readInvitationTerminal(invitationReaderFunc(func(p []byte) (int, error) {
			calls++
			if calls > 1 {
				t.Fatal("attempt to read the next terminal line")
			}
			if len(p) != 4096 {
				t.Errorf("case %d: unexpected terminal buffer size %d", i, len(p))
			}
			return copy(p, tc.input), tc.readErr
		}))
		if calls != 1 || got != tc.want || (err == nil) != (tc.want != "") || (err != nil && (strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), c))) {
			t.Errorf("case %d: unexpected terminal result", i)
		}
	}
}

func TestInvitationRejectedBeforeProvision(t *testing.T) {
	for _, entry := range []string{"setup --clients codex", "client setup codex", "connect codex", "client connect codex"} {
		t.Run(entry, func(t *testing.T) {
			home := adapterCLIHome(t)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusForbidden)
			}))
			defer server.Close()
			cmd := NewRoot()
			cmd.SetArgs(append(strings.Fields(entry), "--server", server.URL, "--profile", "work", "--invite-stdin", "--json"))
			const code = "private-invitation"
			cmd.SetIn(strings.NewReader(code + strings.Repeat(" ", 202-len(code)) + "another\n"))
			var out, diag bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&diag)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "too long") || calls.Load() != 0 || out.Len() != 0 || strings.Contains(err.Error()+diag.String(), code) {
				t.Fatal("expected local rejection without transmission or disclosure")
			}
			if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); !os.IsNotExist(err) {
				t.Fatal("unexpected client configuration")
			}
		})
	}
}
