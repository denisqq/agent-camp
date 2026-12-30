package clients

import (
	"encoding/json"
	"strings"
	"testing"
)

func matrixPathFor(key string) matrixPath {
	for _, path := range matrixPathList {
		if path.key == key {
			return path
		}
	}
	panic("unknown path " + key)
}

// A documented disabled flag on Camp's own entry survives a reconnect and is
// reported with an actionable hint (R13): OpenCode v1 `enabled: false`
// (upstream v1 docs), OpenCode v2 `disabled: true`, Codex `enabled = false`.
func TestReconnectKeepsDocumentedDisabledFlag(t *testing.T) {
	cases := []struct {
		key, codexLine, keptRaw, hint string
		extra                         map[string]any
	}{
		{key: "opencode", extra: map[string]any{"enabled": false}, keptRaw: `"enabled": false`, hint: "remove the enabled key"},
		{key: "opencode-v2", extra: map[string]any{"disabled": true}, keptRaw: `"disabled": true`, hint: "remove the disabled key"},
		{key: "codex", codexLine: "enabled = false\n", keptRaw: "enabled = false", hint: "remove `enabled = false`"},
	}
	for _, test := range cases {
		t.Run(test.key, func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := launcherFile(t, home)
			path := matrixPathFor(test.key)
			extra := any(test.extra)
			if test.codexLine != "" {
				extra = test.codexLine
			}
			path.write(t, home, work, path.render(launcher, bridgeList("local"), extra))
			result, err := path.install(home, work, testProfile(home))
			if err != nil {
				t.Fatalf("disabled own entry not reconnectable: %v", err)
			}
			_, _, raw := path.read(t, home, work)
			if !strings.Contains(raw, test.keptRaw) {
				t.Fatalf("disabled flag dropped on reconnect:\n%s", raw)
			}
			if !strings.Contains(result.Detail, "Kept the Camp server disabled") || !strings.Contains(result.Detail, test.hint) {
				t.Fatalf("detail must report the kept disabled state and how to enable it: %q", result.Detail)
			}
		})
	}
}

// Surplus, malformed or wrong-version flags are foreign: refused with the
// file untouched and nothing else written.
func TestSurplusDisabledFieldsAreForeign(t *testing.T) {
	cases := []struct {
		key   string
		extra any
	}{
		{"claude-code", map[string]any{"disabled": true}},
		{"cursor", map[string]any{"disabled": true}},
		{"gemini", map[string]any{"disabled": true}},
		{"cline", map[string]any{"disabled": false}},
		{"cline", map[string]any{"disabled": "true"}},
		{"cline", map[string]any{"alwaysAllow": []string{}}},
		{"cline", map[string]any{"type": "stdio"}},
		{"zcode", map[string]any{"enabled": true}},
		{"zcode", map[string]any{"enabled": "false"}},
		{"zcode", map[string]any{"disabled": true}},
		{"zcode", map[string]any{"type": "stdio"}},
		{"hermes", map[string]any{"disabled": true}},
		{"opencode", map[string]any{"disabled": true}},
		{"opencode", map[string]any{"enabled": true}},
		{"opencode", map[string]any{"enabled": "false"}},
		{"opencode-v2", map[string]any{"disabled": false}},
		{"opencode-v2", map[string]any{"disabled": "true"}},
		{"opencode-v2", map[string]any{"enabled": false}},
		{"codex", "enabled = true\n"},
		{"codex", "enabled = \"false\"\n"},
		{"codex", "disabled = true\n"},
	}
	for _, test := range cases {
		t.Run(test.key+"/"+strings.ReplaceAll(strings.TrimSpace(renderExtra(test.extra)), "\n", " "), func(t *testing.T) {
			clearNativeEnv(t)
			home := isolatedClientHome(t)
			work := t.TempDir()
			t.Chdir(work)
			launcher := launcherFile(t, home)
			path := matrixPathFor(test.key)
			config, original := path.write(t, home, work, path.render(launcher, bridgeList("local"), test.extra))
			if _, err := path.install(home, work, testProfile(home)); err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("surplus flag accepted: %v", err)
			}
			assertUntouched(t, config, original)
			for _, ancillary := range path.ancillary(home, work) {
				assertNoWrites(t, ancillary)
			}
		})
	}
}

func renderExtra(extra any) string {
	switch value := extra.(type) {
	case string:
		return value
	case map[string]any:
		parts := ""
		for key, item := range value {
			parts += key + "=" + strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(mustJSON(item)), "\n", ""), " ", "")) + " "
		}
		return parts
	}
	return ""
}

func mustJSON(value any) []byte {
	body, err := jsonMarshalBytes(value)
	if err != nil {
		panic(err)
	}
	return body
}

func jsonMarshalBytes(value any) ([]byte, error) { return json.Marshal(value) }
