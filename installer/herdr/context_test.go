package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentSpaceUsesTerminalLabelAndMatchingProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERDR_APP_HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("HC_TERMINAL_ID", "t1")
	const shared = `{"camp.agent-space.spOne":{"profile":"local","server":"https://one","space":"docs-one"},"camp.agent-space.spTwo":{"profile":"local","server":"https://one","space":"docs-two"}}`
	if err := os.WriteFile(filepath.Join(home, "shared.json"), []byte(shared), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ label, profile, server, want string }{
		{"spOne", "local", "https://one", "docs-one"},
		{"spTwo", "local", "https://one", "docs-two"},
		{"spTwo", "local", "https://other", ""},
		{"spTwo", "other", "https://one", ""},
		{"unbound", "local", "https://one", ""},
	} {
		hc := "#!/bin/sh\nprintf '%s' '{\"labels\":{\"herdr.space\":\"" + test.label + "\"}}'\n"
		if err := os.WriteFile(filepath.Join(home, "hc"), []byte(hc), 0700); err != nil {
			t.Fatal(err)
		}
		if result := AgentSpace(t.Context(), test.profile, test.server); result != test.want {
			t.Errorf("label %q, got %q want %q", test.label, result, test.want)
		}
	}
}

func TestAgentSpaceKeepsBindingAcrossBridgeRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERDR_APP_HOME", home)
	t.Setenv("HC_TERMINAL_ID", "t1")
	t.Setenv("PATH", home)
	t.Setenv("FAKE_HERDR", home)
	const hc = `#!/bin/sh
case "$1" in
get)
  pinned=
  if IFS= read -r entry < "$FAKE_HERDR/$4.pin" 2>/dev/null; then
    pinned=",\"${entry%%=*}\":\"${entry#*=}\""
  fi
  printf '{"labels":{"herdr.space":"spOne"%s}}' "$pinned"
  ;;
label)
  printf '%s\n' "$4" > "$FAKE_HERDR/$3.pin"
  ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(home, "hc"), []byte(hc), 0700); err != nil {
		t.Fatal(err)
	}
	setBinding := func(space string) {
		t.Helper()
		value := `{"camp.agent-space.spOne":{"profile":"local","server":"https://one","space":"` + space + `"}}`
		if err := os.WriteFile(filepath.Join(home, "shared.json"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	assertSpace := func(want string) {
		t.Helper()
		if got := AgentSpace(t.Context(), "local", "https://one"); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	setBinding("first")
	assertSpace("first")
	setBinding("second")
	assertSpace("first")
	t.Setenv("HC_TERMINAL_ID", "t2")
	assertSpace("second")
	t.Setenv("HC_TERMINAL_ID", "t3")
	setBinding("")
	assertSpace("")
	setBinding("third")
	assertSpace("")
}
