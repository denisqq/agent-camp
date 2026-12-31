package campcli

import (
	"errors"
	"io"
	"os"
	"strings"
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
