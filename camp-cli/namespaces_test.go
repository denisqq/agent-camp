package campcli

import (
	"bytes"
	"strings"
	"testing"
)

func TestNamespaceClientSetupPreview(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"client", "setup", "--non-interactive", "--print"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "mcpServers") {
		t.Fatalf("expected bridge configuration, got %q", out.String())
	}
}

func TestNamespaceCommands(t *testing.T) {
	for _, path := range [][]string{
		{"server", "setup"}, {"server", "serve"}, {"server", "backup"},
		{"server", "restore"}, {"server", "up"}, {"server", "down"},
		{"server", "status"}, {"client", "setup"}, {"client", "doctor"},
		{"workspace", "map"}, {"setup"}, {"connect"}, {"bridge"},
	} {
		cmd, args, err := NewRoot().Find(path)
		if err != nil || len(args) != 0 || cmd.Name() != path[len(path)-1] {
			t.Errorf("%v resolved to %v, remaining %v, error %v", path, cmd, args, err)
		}
	}
}
