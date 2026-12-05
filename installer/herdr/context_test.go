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
