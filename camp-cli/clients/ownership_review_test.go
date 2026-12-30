package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
)

// A path proof (P1 current launcher, P2 registered launcher) accepts a
// regular file or a path that does not exist yet (the test-covered absent
// old launcher); an existing directory or other non-regular file, and a path
// that cannot be resolved, prove nothing (R9).
func TestPathProofRefusesNonRegularAndUnresolved(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	dir := filepath.Join(home, "dir-camp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if proof, ok := commandProof(dir, profiles.Profile{Launcher: dir}, nil); ok {
		t.Fatalf("directory accepted as the current launcher under %q", proof)
	}
	if proof, ok := commandProof(dir, profiles.Profile{Launcher: launcher}, []string{dir}); ok {
		t.Fatalf("directory accepted as a registered launcher under %q", proof)
	}
	if proof, ok := commandProof(dir, profiles.Profile{Launcher: launcher}, []string{dir, launcher}); ok {
		t.Fatalf("directory command accepted although the list also holds the real launcher: %q", proof)
	}
	// A path below a regular file cannot be resolved at all.
	blocked := filepath.Join(launcher, "camp")
	if proof, ok := commandProof(blocked, profiles.Profile{Launcher: blocked}, []string{blocked}); ok {
		t.Fatalf("unresolvable path accepted under %q", proof)
	}
	// The absent old launcher stays provable when its path equals a registered one.
	absent := filepath.Join(home, "absent", "camp")
	if proof, ok := commandProof(absent, profiles.Profile{Launcher: launcher}, []string{absent}); !ok || proof != "registered launcher" {
		t.Fatalf("absent registered launcher no longer proven: %q %v", proof, ok)
	}
	if proof, ok := commandProof(absent, profiles.Profile{Launcher: absent}, nil); !ok || proof != "same launcher" {
		t.Fatalf("absent current launcher no longer proven: %q %v", proof, ok)
	}
}

// The enable hint recommends only an action a reconnect accepts: removing
// the flag key. Flipping the boolean would be refused as foreign on the next
// connect, because Camp never writes that value.
func TestEnableHintRecommendsOnlyRemoval(t *testing.T) {
	for key, forbidden := range map[string][]string{
		"zcode":       {"set enabled to true", "true"},
		"opencode":    {"set enabled to true", "true"},
		"opencode-v2": {"set disabled to false", "false"},
	} {
		shape := nativeEntryShape(Client{Key: key})
		for _, text := range forbidden {
			if strings.Contains(shape.enableHint, text) {
				t.Fatalf("%s hint recommends a rejected value: %q", key, shape.enableHint)
			}
		}
		if !strings.Contains(shape.enableHint, "remove the "+shape.disabledKey+" key") {
			t.Fatalf("%s hint must tell the user to remove the key: %q", key, shape.enableHint)
		}
	}
	if !strings.Contains(codexEntryShape().enableHint, "remove `enabled = false`") {
		t.Fatalf("codex hint must recommend removal: %q", codexEntryShape().enableHint)
	}
}

// Full recovery (R13): a disabled own entry is kept and reported; once the
// user removes the flag key as told, the next reconnect enables the server,
// and foreign settings in the same file survive both steps.
func TestDisabledRecoveryAfterRemovingTheKey(t *testing.T) {
	cases := []struct {
		key  string
		flag map[string]any
	}{
		{"cline", map[string]any{"disabled": true}},
		{"zcode", map[string]any{"enabled": false}},
		{"opencode", map[string]any{"enabled": false}},
		{"opencode-v2", map[string]any{"disabled": true}},
	}
	for _, test := range cases {
		t.Run(test.key, func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := launcherFile(t, home)
			path := matrixPathFor(test.key)
			// A foreign server and a foreign top-level setting share the file.
			config := path.configPath(home, work)
			writeFile(t, config, strings.Replace(path.wrap(path.render(launcher, bridgeList("local"), test.flag)), `"other": {"command": "other"}`, `"other": {"command": "other", "env": {"KEEP": "yes"}}`, 1))
			original := readRaw(t, config)
			result, err := path.install(home, work, testProfile(home))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(result.Detail, "Kept the Camp server disabled") || !strings.Contains(result.Detail, "remove the ") {
				t.Fatalf("first reconnect must keep the flag and recommend removal: %q", result.Detail)
			}
			afterKeep := readRaw(t, config)
			if !strings.Contains(afterKeep, `"KEEP": "yes"`) || !strings.Contains(afterKeep, `"theme"`) && !strings.Contains(afterKeep, "model") {
				t.Fatalf("foreign settings lost while keeping the flag:\n%s", afterKeep)
			}
			// The user follows the hint: the key is removed from the entry, the
			// entry itself stays.
			doc, err := nativeDocument([]byte(afterKeep))
			if err != nil {
				t.Fatal(err)
			}
			servers, ok := doc[path.container].(map[string]any)
			if !ok {
				t.Fatalf("%s is not an object:\n%s", path.container, afterKeep)
			}
			if path.nested {
				if servers, ok = servers["servers"].(map[string]any); !ok {
					t.Fatal("mcp.servers is not an object")
				}
			}
			entry, ok := servers["agent-camp"].(map[string]any)
			if !ok {
				t.Fatal("agent-camp entry missing")
			}
			for key := range test.flag {
				delete(entry, key)
			}
			cleaned, err := marshalConfig(doc)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, config, string(cleaned))
			result, err = path.install(home, work, testProfile(home))
			if err != nil {
				t.Fatalf("reconnect after following the hint refused: %v", err)
			}
			if strings.Contains(result.Detail, "Kept the Camp server disabled") {
				t.Fatalf("server still reported disabled after recovery: %q", result.Detail)
			}
			final := readRaw(t, config)
			if strings.Contains(final, "enabled = false") || strings.Contains(final, `"enabled": false`) || strings.Contains(final, `"disabled": true`) {
				t.Fatalf("flag reappeared after recovery:\n%s", final)
			}
			if !strings.Contains(final, `"KEEP": "yes"`) || !strings.Contains(final, `"theme"`) && !strings.Contains(final, "model") {
				t.Fatalf("foreign settings lost during recovery:\n%s", final)
			}
			_ = original
		})
	}
	t.Run("codex", func(t *testing.T) {
		clearNativeEnv(t)
		home := isolatedClientHome(t)
		work := t.TempDir()
		t.Chdir(work)
		launcher := launcherFile(t, home)
		path := matrixPathFor("codex")
		config := path.configPath(home, work)
		writeFile(t, config, "model = \"x\"\n[mcp_servers.other]\ncommand = \"other\"\n[mcp_servers.agent-camp]\ncommand = \""+launcher+"\"\nargs = [\"bridge\", \"--profile\", \"local\"]\nenabled = false\n")
		result, err := path.install(home, work, testProfile(home))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Detail, "Kept the Camp server disabled") || !strings.Contains(result.Detail, "remove `enabled = false`") {
			t.Fatalf("codex hint must recommend removal: %q", result.Detail)
		}
		afterKeep := readRaw(t, config)
		if !strings.Contains(afterKeep, "enabled = false") || !strings.Contains(afterKeep, "[mcp_servers.other]") || !strings.Contains(afterKeep, "model = \"x\"") {
			t.Fatalf("codex keep step lost the flag or foreign settings:\n%s", afterKeep)
		}
		writeFile(t, config, strings.Replace(afterKeep, "enabled = false\n", "", 1))
		result, err = path.install(home, work, testProfile(home))
		if err != nil {
			t.Fatalf("codex reconnect after following the hint refused: %v", err)
		}
		final := readRaw(t, config)
		if strings.Contains(final, "enabled = false") || strings.Contains(result.Detail, "Kept the Camp server disabled") || !strings.Contains(final, "[mcp_servers.other]") {
			t.Fatalf("codex recovery incomplete:\n%s\n%s", final, result.Detail)
		}
	})
}

// P3 hashes only bounded regular opened files: distinct paths with equal
// bytes are accepted; a different program, a symlink, a directory, a file
// past the byte cap, and a file that changes between check and open prove
// nothing. Nothing is executed.
func TestContentProofIsBoundedAndRegular(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	same := filepath.Join(home, "same", "camp")
	writeFile(t, same, "synthetic-launcher-v1")
	if proof, ok := commandProof(same, profiles.Profile{Launcher: launcher}, nil); !ok || proof != "same program" {
		t.Fatalf("distinct paths with equal bytes must pass P3: %q %v", proof, ok)
	}
	link := filepath.Join(home, "same-link")
	if err := os.Symlink(launcher, link); err != nil {
		t.Fatal(err)
	}
	if proof, ok := commandProof(link, profiles.Profile{Launcher: launcher}, nil); ok {
		t.Fatalf("symlink passed P3: %q", proof)
	}
	oversized := filepath.Join(home, "oversized", "camp")
	writeFile(t, oversized, "")
	f, err := os.OpenFile(oversized, os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxLauncherBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if proof, ok := commandProof(oversized, profiles.Profile{Launcher: launcher}, nil); ok {
		t.Fatalf("file past the byte cap passed P3: %q", proof)
	}
}

// Same-file check: the descriptor that is hashed must be the file that was
// checked. A directory or device swapped in for the launcher fails closed.
func TestContentProofFailsClosedOnSwappedFile(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	moved := filepath.Join(home, "moved", "camp")
	writeFile(t, moved, "synthetic-launcher-v1")
	if !sameProgram(moved, launcher) {
		t.Fatal("equal regular files must compare equal")
	}
	if err := os.Remove(moved); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(moved, 0o755); err != nil {
		t.Fatal(err)
	}
	if sameProgram(moved, launcher) {
		t.Fatal("directory swapped in for the compared file must fail closed")
	}
}
