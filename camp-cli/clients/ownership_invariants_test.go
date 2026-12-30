package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"go.yaml.in/yaml/v3"
)

// A path proof compares and stats one really interpreted path. Intermediate
// symlinks are resolved before the comparison; "." and ".." components, which
// Clean would collapse differently from the OS, prove nothing; the absent
// registered launcher keeps its recorded path.
func TestPathProofUsesOneInterpretedPath(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	// link -> real/sub: the OS interprets link/../camp as real/camp, Clean
	// collapses it to home/camp. The collapsed form must not pass for the
	// launcher at home/camp.
	if err := os.MkdirAll(filepath.Join(home, "real", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(home, "real", "camp")
	writeFile(t, foreign, "foreign-program")
	if err := os.Symlink(filepath.Join(home, "real", "sub"), filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	viaDotDot := home + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "camp"
	if proof, ok := commandProof(viaDotDot, profiles.Profile{Launcher: launcher}, nil); ok {
		t.Fatalf("Clean-equal path with an ambiguous .. component accepted: %q", proof)
	}
	if proof, ok := commandProof(home+string(filepath.Separator)+"."+string(filepath.Separator)+"camp", profiles.Profile{Launcher: launcher}, nil); ok {
		t.Fatalf("path with a . component accepted: %q", proof)
	}
	// The same file reached through an intermediate symlink is still proven.
	if err := os.MkdirAll(filepath.Join(home, "alias"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(home, "alias", "home")); err != nil {
		t.Fatal(err)
	}
	if proof, ok := commandProof(filepath.Join(home, "alias", "home", "camp"), profiles.Profile{Launcher: launcher}, nil); !ok || proof != "same launcher" {
		t.Fatalf("same file through an intermediate symlink not proven: %q %v", proof, ok)
	}
	// Absent registered launcher keeps its policy.
	absent := filepath.Join(home, "absent", "camp")
	if proof, ok := commandProof(absent, profiles.Profile{Launcher: launcher}, []string{absent}); !ok || proof != "registered launcher" {
		t.Fatalf("absent registered launcher not proven: %q %v", proof, ok)
	}
	// A registered path whose parent is a file is unknown, not proven.
	if proof, ok := commandProof(filepath.Join(launcher, "camp"), profiles.Profile{Launcher: launcher}, []string{filepath.Join(launcher, "camp")}); ok {
		t.Fatalf("unresolvable path accepted: %q", proof)
	}
}

// Codex TOML: values are parsed, not trimmed; inline comments are honoured
// outside strings and kept on the preserved disabled line; an empty same-name
// table at EOF is refused instead of being reported as a replaced entry.
func TestCodexTomlSyntaxIsParsedNotTrimmed(t *testing.T) {
	t.Run("literal string and inline comments", func(t *testing.T) {
		home := isolatedClientHome(t)
		launcher := launcherFile(t, home)
		config := filepath.Join(home, ".codex", "config.toml")
		writeFile(t, config, "model = \"x\" # mine\n[mcp_servers.agent-camp] # the Camp table\ncommand = '"+launcher+"' # the bridge\nargs = ['bridge', '--profile', 'local'] # keep\nenabled = false # keep off\n")
		result, err := Install(Codex, Scope{}, testProfile(home), "")
		if err != nil {
			t.Fatalf("valid Camp table with comments refused: %v", err)
		}
		body := readRaw(t, config)
		if !strings.Contains(body, "enabled = false # keep off") || !strings.Contains(result.Detail, "Kept the Camp server disabled") {
			t.Fatalf("disabled line with its comment not preserved:\n%s\n%s", body, result.Detail)
		}
		if !strings.Contains(body, "model = \"x\" # mine") || !strings.Contains(body, "[mcp_servers.agent-camp] # the Camp table") {
			t.Fatalf("foreign comment or header comment lost:\n%s", body)
		}
	})
	t.Run("hash inside a string is not a comment", func(t *testing.T) {
		home := isolatedClientHome(t)
		launcher := filepath.Join(home, "camp#1")
		writeFile(t, launcher, "synthetic-launcher-v1")
		profile := testProfile(home)
		profile.Launcher = launcher
		config := filepath.Join(home, ".codex", "config.toml")
		writeFile(t, config, "[mcp_servers.agent-camp]\ncommand = \""+launcher+"\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n")
		if _, err := Install(Codex, Scope{}, profile, ""); err != nil {
			t.Fatalf("launcher path containing # refused: %v", err)
		}
		if !strings.Contains(readRaw(t, config), "command = \""+launcher+"\"") {
			t.Fatal("launcher not written back")
		}
	})
	for name, table := range map[string]string{
		"empty table at EOF without newline": "[mcp_servers.agent-camp]",
		"empty table at EOF with newline":    "[mcp_servers.agent-camp]\n",
		"table with only a comment":          "[mcp_servers.agent-camp]\n# nothing here\n",
		"escaped unterminated string":        "[mcp_servers.agent-camp]\ncommand = \"unterminated\nargs = [\"bridge\", \"--profile\", \"local\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			launcherFile(t, home)
			config := filepath.Join(home, ".codex", "config.toml")
			original := "model = \"x\"\n" + table
			writeFile(t, config, original)
			// Refused either by the table guard or by the whole-file string
			// balance check; both leave the file untouched.
			if _, err := Install(Codex, Scope{}, testProfile(home), ""); err == nil || !(strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "unterminated string")) {
				t.Fatalf("incomplete or ambiguous table reported as replaced: %v", err)
			}
			assertUntouched(t, config, original)
			assertNoWrites(t, filepath.Join(home, ".codex", "AGENTS.md"))
			assertNoWrites(t, filepath.Join(home, ".agents"))
		})
	}
	t.Run("string value parser", func(t *testing.T) {
		for raw, want := range map[string]string{
			`"plain"`: "plain", `'literal'`: "literal", `"a\"b"`: `a"b`, `'a"b'`: `a"b`, `"tab\there"`: "tab\there",
		} {
			if got, ok := tomlStringValue(raw); !ok || got != want {
				t.Fatalf("%s parsed as %q (%v), want %q", raw, got, ok, want)
			}
		}
		for _, raw := range []string{`"unterminated`, `'unterminated`, `bare`, `""x`, `"""multi"""`} {
			if got, ok := tomlStringValue(raw); ok {
				t.Fatalf("%s accepted as %q", raw, got)
			}
		}
	})
}

// Generic JSON refuses duplicate keys anywhere in the file before the
// ownership check: a collapsed duplicate could make Camp's guard see a
// different value than the client does.
func TestGenericJSONRefusesDuplicateKeys(t *testing.T) {
	for name, entry := range map[string]string{
		"duplicate command":     `{"command":"other","command":"<LAUNCHER>","args":["bridge","--profile","local"]}`,
		"duplicate args":        `{"command":"<LAUNCHER>","args":["bridge","--profile","local"],"args":["bridge","--profile","local"]}`,
		"duplicate server name": `{"command":"<LAUNCHER>","args":["bridge","--profile","local"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := launcherFile(t, home)
			body := strings.ReplaceAll(entry, "<LAUNCHER>", launcher)
			path := filepath.Join(work, ".mcp.json")
			if name == "duplicate server name" {
				body = `{"mcpServers":{"agent-camp":` + body + `,"agent-camp":` + body + `}}`
			} else {
				body = `{"mcpServers":{"agent-camp":` + body + `}}`
			}
			writeFile(t, path, body)
			if _, err := Install(ClaudeCode, Scope{Project: true, Root: work}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Fatalf("duplicate key accepted: %v", err)
			}
			assertUntouched(t, path, body)
			assertNoWrites(t, filepath.Join(work, ".claude"))
		})
	}
	t.Run("duplicate inside a foreign server", func(t *testing.T) {
		clearNativeEnv(t)
		home := isolatedClientHome(t)
		work := t.TempDir()
		t.Chdir(work)
		launcherFile(t, home)
		path := filepath.Join(work, ".mcp.json")
		body := `{"mcpServers":{"other":{"command":"x","command":"y"},"agent-camp":{"command":"` + filepath.Join(home, "camp") + `","args":["bridge","--profile","local"]}}}`
		writeFile(t, path, body)
		if _, err := Install(ClaudeCode, Scope{Project: true, Root: work}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("duplicate key inside a foreign entry accepted: %v", err)
		}
		assertUntouched(t, path, body)
	})
}

// Hermes YAML: field values must be strings where the shape requires them;
// integers, booleans and other tagged scalars are not Camp's entry.
// Hermes YAML: field values must be strings where the shape requires them.
// Every negative case names the proven synthetic launcher as the command, so
// only the field type, tag or key type can cause the refusal.
func TestHermesYAMLRejectsNonStringFields(t *testing.T) {
	for name, body := range map[string]string{
		"integer command":   "mcp_servers:\n  agent-camp:\n    command: 123\n    args: [\"bridge\", \"--profile\", \"local\"]\n",
		"boolean command":   "mcp_servers:\n  agent-camp:\n    command: true\n    args: [\"bridge\", \"--profile\", \"local\"]\n",
		"integer in args":   "mcp_servers:\n  agent-camp:\n    command: LAUNCHER\n    args: [\"bridge\", \"--profile\", 1]\n",
		"tagged mapping":    "mcp_servers:\n  agent-camp: !custom\n    command: LAUNCHER\n    args: [\"bridge\", \"--profile\", \"local\"]\n",
		"non-string key":    "mcp_servers:\n  agent-camp:\n    1: LAUNCHER\n    args: [\"bridge\", \"--profile\", \"local\"]\n",
		"timestamp command": "mcp_servers:\n  agent-camp:\n    command: 2001-12-14\n    args: [\"bridge\", \"--profile\", \"local\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := launcherFile(t, home)
			path := filepath.Join(home, ".hermes", "config.yaml")
			body := strings.ReplaceAll(body, "LAUNCHER", launcher)
			writeFile(t, filepath.Join(home, ".hermes", "SOUL.md"), "# identity\n")
			// The same shape with string fields and the proven launcher is
			// accepted, so the refusal below is caused by the type, tag or
			// key type alone — not by an unprovable command or a parse error.
			writeFile(t, path, "mcp_servers:\n  agent-camp:\n    command: "+launcher+"\n    args: [\"bridge\", \"--profile\", \"local\"]\n")
			if _, err := Install(Hermes, Scope{Root: work}, testProfile(home), ""); err != nil {
				t.Fatalf("string-valued control fixture refused: %v", err)
			}
			// The successful control install leaves its own backup; the
			// negative install below must leave nothing new behind.
			if err := os.Remove(path + ".camp-backup"); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			writeFile(t, path, body)
			_, err := Install(Hermes, Scope{Root: work}, testProfile(home), "")
			if err == nil {
				t.Fatalf("non-string field accepted")
			}
			if name != "non-string key" && !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("refused for the wrong reason (parse error instead of type): %v", err)
			}
			if !strings.Contains(err.Error(), "already exists") && !strings.Contains(err.Error(), "ambiguous YAML") {
				t.Fatalf("unexpected refusal: %v", err)
			}
			// The file is byte-identical and no new backup exists; the skill
			// directory was legitimately written by the control install, and
			// the no-ancillary-write property of refusals is covered by the
			// ownership matrix for the Hermes path.
			assertUntouched(t, path, body)
		})
	}
	t.Run("explicit string tag is a string", func(t *testing.T) {
		var node yaml.Node
		if err := yaml.Unmarshal([]byte("command: !!str 123\n"), &node); err != nil {
			t.Fatal(err)
		}
		value, ok := yamlMapping(node.Content[0])
		if !ok || value["command"] != "123" {
			t.Fatalf("!!str scalar not treated as a string: %v %v", value, ok)
		}
	})
}

// A path that ends in a separator is not a file path; canonicalization must
// not drop the separator and turn it into the launcher. Empty components are
// refused for the same reason (Camp never writes them); the absent
// registered launcher keeps its recorded path.
func TestPathProofRejectsTrailingSeparatorAndEmptyComponents(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	cases := map[string]string{
		"trailing slash":         launcher + "/",
		"trailing double slash":  launcher + "//",
		"empty middle component": home + "//camp",
	}
	if runtime.GOOS == "windows" {
		// Both separators end a path on Windows.
		cases["trailing backslash"] = launcher + "\\"
		cases["trailing alt slash"] = launcher + "/"
	}
	for name, command := range cases {
		if proof, ok := commandProof(command, profiles.Profile{Launcher: launcher}, nil); ok {
			t.Fatalf("%s accepted as the current launcher: %q", name, proof)
		}
		if proof, ok := commandProof(command, profiles.Profile{Launcher: launcher}, []string{command}); ok {
			t.Fatalf("%s accepted as a registered launcher: %q", name, proof)
		}
	}
	if runtime.GOOS != "windows" {
		// On Unix a backslash is an ordinary filename character: camp\ is a
		// different file, never the launcher camp.
		if proof, ok := commandProof(launcher+"\\", profiles.Profile{Launcher: launcher}, nil); ok {
			t.Fatalf("backslash-named file accepted as the current launcher: %q", proof)
		}
	}
	absent := filepath.Join(home, "absent", "camp")
	if proof, ok := commandProof(absent, profiles.Profile{Launcher: launcher}, []string{absent}); !ok || proof != "registered launcher" {
		t.Fatalf("absent registered launcher policy lost: %q %v", proof, ok)
	}
}

// Codex TOML: only a table Camp can parse completely is touched; an empty
// command, a duplicate key, or a header with trailing junk is refused with the
// file untouched, while a valid table with comments (including a valid
// disabled line with its comment) is accepted and preserved.
func TestCodexTomlStrictValidation(t *testing.T) {
	for name, table := range map[string]string{
		"empty command":        "[mcp_servers.agent-camp]\ncommand = \"\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n",
		"duplicate command":    "[mcp_servers.agent-camp]\ncommand = \"%s\"\ncommand = \"%s\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n",
		"duplicate enabled":    "[mcp_servers.agent-camp]\ncommand = \"%s\"\nargs = [\"bridge\", \"--profile\", \"local\"]\nenabled = false\nenabled = false\n",
		"header trailing junk": "[mcp_servers.agent-camp] junk\ncommand = \"%s\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n",
		// Invalid TOML elsewhere in the file must not be touched either.
		"unterminated foreign string": "model = \"x\n[mcp_servers.agent-camp]\ncommand = \"%s\"\nargs = [\"bridge\", \"--profile\", \"local\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			launcher := launcherFile(t, home)
			config := filepath.Join(home, ".codex", "config.toml")
			count := strings.Count(table, "%s")
			args := make([]any, count)
			for i := range args {
				args[i] = launcher
			}
			original := "model = \"x\"\n" + fmt.Sprintf(table, args...)
			writeFile(t, config, original)
			// Refused either by the table guard ("already exists") or by the
			// header validator ("trailing text"); both leave the file untouched.
			if _, err := Install(Codex, Scope{}, testProfile(home), ""); err == nil || !(strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "trailing text") || strings.Contains(err.Error(), "unterminated string") || strings.Contains(err.Error(), "cannot confirm")) {
				t.Fatalf("ambiguous or invalid TOML accepted: %v", err)
			}
			assertUntouched(t, config, original)
			assertNoWrites(t, filepath.Join(home, ".codex", "AGENTS.md"))
			assertNoWrites(t, filepath.Join(home, ".agents"))
		})
	}
}

// Codex config.toml is rewritten only when every line outside Camp's table is
// confirmed TOML: a key without a value, a bare word, an unclosed array or
// inline table, or a value Camp cannot confirm refuses the whole write. A
// valid sibling table after Camp's table survives a reconnect byte for byte,
// while a real child table of Camp's table is refused untouched.
func TestCodexForeignTOMLGate(t *testing.T) {
	own := func(launcher string) string {
		return "[mcp_servers.agent-camp]\ncommand = \"" + launcher + "\"\nargs = ['bridge', '--profile', 'local']\n"
	}
	t.Run("unconfirmed foreign lines refuse the write", func(t *testing.T) {
		// A multi-line array is valid TOML and is confirmed; it is covered
		// by the positive cases in TestCodexTOMLPreservesSettings and the
		// independent review gate, not refused here.
		for name, foreign := range map[string]string{
			"key without value":     "model =\n",
			"bare word value":       "model = gpt\n",
			"unclosed array":        "model = [1,\n",
			"unclosed inline table": "model = {a = 1\n",
			"key without separator": "model \"x\"\n",
		} {
			t.Run(name, func(t *testing.T) {
				home := isolatedClientHome(t)
				launcher := launcherFile(t, home)
				config := filepath.Join(home, ".codex", "config.toml")
				original := "# user config\n" + foreign + own(launcher)
				writeFile(t, config, original)
				if out, err := mergeCodexServer([]byte(original), "agent-camp", testProfile(home)); err == nil {
					t.Fatalf("unconfirmed TOML rewritten (%d bytes):\n%s", len(out), out)
				}
				if _, err := Install(Codex, Scope{}, testProfile(home), ""); err == nil {
					t.Fatal("install wrote into unconfirmed TOML")
				}
				assertUntouched(t, config, original)
				assertNoWrites(t, filepath.Join(home, ".codex", "AGENTS.md"))
				assertNoWrites(t, filepath.Join(home, ".agents"))
			})
		}
	})
	t.Run("valid sibling after the Camp table survives reconnect", func(t *testing.T) {
		home := isolatedClientHome(t)
		launcher := launcherFile(t, home)
		sibling := "[mcp_servers.other] # team server\ncommand = 'other' # literal\nargs = [\"--flag\", 'x']\nenv = {TOKEN = \"t\", N = 3}\n\n[projects.\"/tmp/x\"]\ntrust_level = \"trusted\" # ok\n"
		original := "model = \"gpt-5\" # top\nreasoning = 1_000\nratio = 2.5e-3\nflag = true\nwhen = 1979-05-27T07:32:00Z\nset = [1, 2.0, 'three', \"four\"] # nested\n" + own(launcher) + sibling
		config := filepath.Join(home, ".codex", "config.toml")
		writeFile(t, config, original)
		out, err := mergeCodexServer([]byte(original), "agent-camp", testProfile(home))
		if err != nil {
			t.Fatalf("valid sibling blocks reconnect: %v", err)
		}
		if !strings.Contains(string(out), sibling) {
			t.Fatalf("sibling bytes not preserved verbatim:\n%s", out)
		}
		if strings.Count(string(out), "[mcp_servers.agent-camp]") != 1 || strings.Count(string(out), "[mcp_servers.other]") != 1 {
			t.Fatalf("tables duplicated:\n%s", out)
		}
		if !strings.Contains(string(out), "model = \"gpt-5\" # top") || !strings.Contains(string(out), "reasoning = 1_000") || !strings.Contains(string(out), "when = 1979-05-27T07:32:00Z") {
			t.Fatalf("foreign values changed:\n%s", out)
		}
	})
	t.Run("real child table after the Camp table is refused", func(t *testing.T) {
		home := isolatedClientHome(t)
		launcher := launcherFile(t, home)
		config := filepath.Join(home, ".codex", "config.toml")
		original := own(launcher) + "[mcp_servers.agent-camp.env]\nKEEP = \"yes\"\n"
		writeFile(t, config, original)
		if _, err := Install(Codex, Scope{}, testProfile(home), ""); err == nil || !strings.Contains(err.Error(), "extra settings") {
			t.Fatalf("child table not refused as extra settings: %v", err)
		}
		assertUntouched(t, config, original)
	})
}
