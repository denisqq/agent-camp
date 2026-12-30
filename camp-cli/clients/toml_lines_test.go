package clients

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexTOMLRefusesBeforeWrites(t *testing.T) {
	for name, input := range map[string]string{
		"space after sign":      "n = + 1\n",
		"signed hex":            "n = -0x1\n",
		"leading underscore":    "n = 0x_1\n",
		"trailing underscore":   "n = 0o7_\n",
		"repeated underscore":   "n = 0b1__1\n",
		"leading zero":          "n = 01.2\n",
		"duplicate root key":    "model = 'one'\nmodel = 'two'\n",
		"duplicate sibling key": "[mcp_servers.other]\ncommand = 'one'\ncommand = 'two'\n",
		"quoted alias":          "model = 'one'\n\"mod\\u0065l\" = 'two'\n",
		"dotted alias":          "ui . color = 1\n'ui'.\"color\" = 2\n",
		"value as table":        "ui = {color = 1}\n[ui]\nfont = 2\n",
		"inline duplicate":      "ui = {color = 1, 'color' = 2}\n",
		"duplicate table":       "[ui]\ncolor = 1\n['ui']\nfont = 2\n",
		"split Camp table":      "[mcp_servers.agent-camp]\ncommand = %q\n[mcp_servers . agent-camp]\nargs = ['bridge','--profile','old']\n",
		"detached child":        "[mcp_servers.agent-camp.env]\nKEEP = 'yes'\n[ui]\nfont = 2\n",
		"missing comma":         "[mcp_servers.other]\nargs = [\n 'a' # ,\n 'b',\n]\n",
		"unclosed args":         "[mcp_servers.other]\nargs = [\n 'a', # ]\n[ui]\nfont = 2\n",
		"trailing junk":         "[mcp_servers.other]\nargs = [\n 'a',\n] invalid\n",
		"newline inside string": "args = [\n 'unclosed\n string',\n]\n",
		"multiline string":      "text = \"\"\"\n[mcp_servers.agent-camp]\n\"\"\"\n",
		"duplicate after args":  "args = [\n 'a',\n]\n'args' = ['b']\n",
		"invalid escape":        "args = [\n \"bad\\x41\",\n]\n",
		"extra bridge argument": "[mcp_servers.agent-camp]\ncommand = %q\nargs = [\n'bridge','--profile','old',\n'--extra']\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			launcher := launcherFile(t, home)
			if strings.Contains(input, "%q") {
				input = fmt.Sprintf(input, launcher)
			}
			config := filepath.Join(home, ".codex", "config.toml")
			writeFile(t, config, input)
			if _, err := Install(Codex, Scope{}, testProfile(home), ""); err == nil {
				t.Fatal("ambiguous or malformed config accepted")
			}
			assertUntouched(t, config, input)
			assertNoWrites(t, filepath.Join(home, ".codex", "AGENTS.md"))
			assertNoWrites(t, filepath.Join(home, ".agents"))
		})
	}
}

func TestCodexTOMLPreservesSettings(t *testing.T) {
	for name, foreign := range map[string]string{
		"fraction":                     "ratio = 0.05\n",
		"exponent":                     "n = 1e-05\n",
		"digit separators":             "numbers = [0.0_1, 1E+0_2, 0xF_F, 0b1_0, 0o0_7]\n",
		"quoted hash":                  "model = \"v\\\"#2\" # outside\n[ui]\ncolor = '#abc'\n",
		"multiline args":               "[mcp_servers.other]\r\ncommand = 'other'\r\nargs = [\r\n  '--port', # ]\r\n  '80',\r\n]\r\n",
		"separate keys":                "\"ui.color\" = 1\n[ui]\ncolor = 2\n[other]\ncolor = 3\n",
		"date before comment":          "when = 1979-05-27 # birthday\n",
		"number before hyphenated key": "n = 1\nab-cd-ef = 2\n",
		"unrelated args":               "[tools.other]\nargs = [1, 2]\n",
		"quoted delimiters":            "[mcp_servers.other]\nargs = [\n  'a,#]', # \"\"\"\n  \"x\\\"#2\",\n]\n",
		"multiline other array":        "notification = [\n 'one', # ]\n 'two',\n]\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := isolatedClientHome(t)
			launcherFile(t, home)
			config := filepath.Join(home, ".codex", "config.toml")
			writeFile(t, config, foreign)
			if _, err := Install(Codex, Scope{}, testProfile(home), ""); err != nil {
				t.Fatal(err)
			}
			first := readRaw(t, config)
			if !strings.HasPrefix(first, foreign) || strings.Count(first, "[mcp_servers.agent-camp]") != 1 {
				t.Fatalf("settings changed or missing Camp table:\n%s", first)
			}
			if _, err := Install(Codex, Scope{}, testProfile(home), ""); err != nil {
				t.Fatal(err)
			}
			if readRaw(t, config) != first {
				t.Fatal("repeat install changed config bytes")
			}
		})
	}
}

func TestCodexTOMLMultilineBridgeArgs(t *testing.T) {
	home := isolatedClientHome(t)
	launcher := launcherFile(t, home)
	config := filepath.Join(home, ".codex", "config.toml")
	before := "model = 'x'\n"
	after := "\n# team settings\n[mcp_servers.other]\ncommand = 'other'\nargs = ['other']\n"
	own := fmt.Sprintf("[mcp_servers.agent-camp]\ncommand = %q\n", launcher) + `args = [
    "bridge", # ] and " are comment text
    '--profile',
    'old',
] # end
enabled = false # stay off
`
	writeFile(t, config, before+own+after)
	result, err := Install(Codex, Scope{}, testProfile(home), "")
	if err != nil {
		t.Fatal(err)
	}
	body := readRaw(t, config)
	if !strings.HasPrefix(body, before) || !strings.Contains(body, after) ||
		!strings.Contains(body, `args = ["bridge", "--profile", "local"]`) ||
		!strings.Contains(body, "enabled = false # stay off") || !strings.Contains(result.Detail, `profile "old"`) {
		t.Fatalf("incorrect reconnect:\n%s\n%s", body, result.Detail)
	}
}
