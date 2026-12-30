package clients

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/denisqq/agent-camp/installer/profiles"
)

func mergeManagedBlock(old, body []byte) ([]byte, error) {
	return mergeInstructionText(string(old), body, 0)
}

func mergeInstructionText(text string, body []byte, markdownStart int) ([]byte, error) {
	starts, ends := strings.Count(text, blockStart), strings.Count(text, blockEnd)
	block := blockStart + "\n" + strings.TrimSpace(string(body)) + "\n" + blockEnd
	if starts == 0 && ends == 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		prefix := text + "\n"
		if inCodeFence(prefix[markdownStart:]) {
			return nil, fmt.Errorf("cannot append Camp instructions inside a code block. Close the Markdown fence before connecting")
		}
		return []byte(prefix + block + "\n"), nil
	}
	if starts != 1 || ends != 1 {
		return nil, fmt.Errorf("malformed or duplicate Camp instruction markers")
	}
	start, end := strings.Index(text, blockStart), strings.Index(text, blockEnd)
	if end < start {
		return nil, fmt.Errorf("reversed Camp instruction markers")
	}
	if start < markdownStart {
		return nil, fmt.Errorf("Camp instruction marker in Cursor frontmatter. Save this file and any .camp-backup separately and check the YAML header")
	}
	if !standaloneMarker(text, start, blockStart) || !standaloneMarker(text, end, blockEnd) {
		return nil, fmt.Errorf("Camp instruction markers must be on separate lines without surrounding spaces. Save this file and any .camp-backup separately, then remove example markers or correct the block boundaries")
	}
	// Replacing the block can itself remove a fence between the two markers.
	if inCodeFence(text[markdownStart:start]) || inCodeFence(text[markdownStart:end]) {
		return nil, fmt.Errorf("Camp instruction marker inside a Markdown code block. Save this file and any .camp-backup separately, then check the fences and remove example markers")
	}
	return []byte(text[:start] + block + text[end+len(blockEnd):]), nil
}

// Whitespace can be Markdown indentation. Only a file-leading BOM may
// precede a marker on the same line.
func standaloneMarker(text string, at int, marker string) bool {
	before, after := text[:at], text[at+len(marker):]
	return (before == "" || before == "\ufeff" || strings.HasSuffix(before, "\n")) &&
		(after == "" || strings.HasPrefix(after, "\n") || strings.HasPrefix(after, "\r\n"))
}

// checkJSONDuplicateKeys rejects a document that spells a key twice in the
// same object: encoding/json silently keeps the last value, so a client and
// Camp could read different entries from one file (R8).
func checkJSONDuplicateKeys(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var value func() error
	value = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key := keyToken.(string)
				if seen[key] {
					return fmt.Errorf("duplicate configuration key %q", key)
				}
				seen[key] = true
				if err := value(); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := value(); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		}
		return nil
	}
	for decoder.More() {
		if err := value(); err != nil {
			return err
		}
	}
	return nil
}

func jsonObject(old []byte) (map[string]any, error) {
	if len(old) == 0 {
		return map[string]any{}, nil
	}
	if err := checkJSONDuplicateKeys(old); err != nil {
		return nil, fmt.Errorf("ambiguous JSON; leaving file untouched: %w", err)
	}
	// Decode reads just one value. Reject trailing data before merging.
	if !json.Valid(old) {
		return nil, fmt.Errorf("invalid JSON; leaving file untouched")
	}
	// Keep unrelated settings exact when the merged document is marshaled.
	decoder := json.NewDecoder(bytes.NewReader(old))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid JSON; leaving file untouched: %w", err)
	}
	if doc == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return doc, nil
}
func objectField(doc map[string]any, key string) (map[string]any, error) {
	value, exists := doc[key]
	if !exists {
		return map[string]any{}, nil
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object", key)
	}
	return obj, nil
}
func marshalConfig(doc map[string]any) ([]byte, error) {
	body, err := json.MarshalIndent(doc, "", "  ")
	return append(body, '\n'), err
}

func mergeClaudeHook(old []byte, launcher string) ([]byte, error) {
	doc, err := jsonObject(old)
	if err != nil {
		return nil, err
	}
	hooks, err := objectField(doc, "hooks")
	if err != nil {
		return nil, err
	}
	var entries []any
	if value, ok := hooks["SessionStart"]; ok {
		var valid bool
		entries, valid = value.([]any)
		if !valid {
			return nil, fmt.Errorf("SessionStart must be an array")
		}
	}
	command := launcher
	var kept []any
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("SessionStart entry must be an object")
		}
		handlers, ok := entry["hooks"].([]any)
		if !ok {
			return nil, fmt.Errorf("SessionStart hooks must be an array")
		}
		remaining := make([]any, 0, len(handlers))
		for _, handler := range handlers {
			h, ok := handler.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("hook must be an object")
			}
			if h["statusMessage"] != hookOwner && h["statusMessage"] != legacyHookOwner {
				remaining = append(remaining, handler)
			}
		}
		if len(remaining) > 0 {
			entry["hooks"] = remaining
			kept = append(kept, entry)
		}
	}
	kept = append(kept, map[string]any{"matcher": "startup|resume|clear|compact", "hooks": []any{map[string]any{"type": "command", "command": command, "args": []string{"bootstrap", "--format", "claude-code"}, "statusMessage": hookOwner, "timeout": 5}}})
	hooks["SessionStart"] = kept
	doc["hooks"] = hooks
	return marshalConfig(doc)
}

// Replace only this server table and refuse child tables; all other TOML bytes survive.
// Refuse multiline strings rather than misidentifying a header inside one.
func mergeCodexServer(old []byte, name string, profile profiles.Profile) ([]byte, error) {
	return mergeCodexServerInfo(old, name, profile, nil, nil)
}

// mergeCodexServerInfo also reports what a reconnect changed through note.
func mergeCodexServerInfo(old []byte, name string, profile profiles.Profile, launchers []string, note *string) ([]byte, error) {
	text := string(old)
	target := "mcp_servers." + name
	scan := tomlScan{s: text}
	var root tomlTable
	table := &root
	var out strings.Builder
	var existing []tomlStatement
	var targetComment string
	insertAt := -1
	inTarget, inServers := false, false
	for !scan.done() {
		start := scan.i
		stmt, err := scan.statement()
		if err != nil {
			return nil, err
		}
		path := stmt.path
		switch {
		case path == nil:
			// Preserve blank lines and standalone comments, even between
			// the Camp entry and the next server's settings.
		case stmt.header:
			if path[0] == "mcp_servers" && stmt.quoted {
				return nil, fmt.Errorf("quoted MCP table names require manual Camp configuration")
			}
			if !root.define(path, true) {
				return nil, fmt.Errorf("duplicate or conflicting table in config.toml; file left untouched")
			}
			table = &root
			for _, key := range path {
				table = table.children[key]
			}
			inServers = len(path) == 1 && path[0] == "mcp_servers"
			inTarget = len(path) >= 2 && path[0] == "mcp_servers" && path[1] == name
			if inTarget {
				if len(path) > 2 {
					return nil, fmt.Errorf("MCP server %q has extra settings in config.toml; remove or rename it before connecting Codex (existing entry left untouched)", name)
				}
				insertAt = out.Len()
				targetComment = stmt.comment
				continue
			}
		default:
			if inServers || table == &root && path[0] == "mcp_servers" {
				return nil, fmt.Errorf("inline or dotted MCP server entries require manual configuration; leaving file untouched")
			}
			if !table.define(path, false) {
				if inTarget {
					return nil, fmt.Errorf("MCP server %q already exists in config.toml with duplicate configuration key %q; remove or rename it before connecting Codex (existing entry left untouched)", name, path[0])
				}
				return nil, fmt.Errorf("duplicate configuration key in config.toml; file left untouched")
			}
			if inTarget {
				existing = append(existing, stmt)
				continue
			}
		}
		out.WriteString(text[start:scan.i])
	}
	var info ownership
	if insertAt >= 0 && len(existing) == 0 {
		return nil, fmt.Errorf("MCP server %q already exists in config.toml as an empty table; remove it or complete it before connecting Codex (existing entry left untouched)", name)
	}
	if err := refuseForeignCodexTable(existing, name, profile, launchers, &info); err != nil {
		return nil, err
	}
	if note != nil && (info.Proof != "" || info.Disabled) {
		*note = ownershipNote(info, codexEntryShape(), profile)
	}
	result, tail := out.String(), ""
	if insertAt >= 0 {
		result, tail = result[:insertAt], result[insertAt:]
	} else if result != "" {
		if !strings.HasSuffix(result, "\n") {
			result += "\n"
		}
		result += "\n"
	}
	result += fmt.Sprintf("[%s]%s\ncommand = %q\nargs = [%q, %q, %q]\n", target, disabledCommentSuffix(targetComment), profile.Launcher, "bridge", "--profile", profile.Name)
	// Codex filters the environment of stdio MCP servers. Forward the
	// terminal address and config paths so the bridge can find its binding.
	result += "env_vars = [\"HC_TERMINAL_ID\", \"HC_SOCKET\", \"HERDR_APP_HOME\", \"CAMP_CLIENT_CONFIG_DIR\", \"XDG_CONFIG_HOME\"]\n"
	if info.Disabled {
		// Codex documents mcp_servers.<id>.enabled as "Disable an MCP server
		// without removing its configuration"; a disabled own entry stays so,
		// and the user's comment on that line travels with it.
		result += "enabled = false" + disabledCommentSuffix(info.DisabledComment) + "\n"
	}
	return []byte(result + tail), nil
}

// refuseForeignCodexTable keeps a differently defined Codex MCP table. Camp
// owns a table only when it has Camp's shape: at most command/args/env_vars,
// args launching the bridge for some profile, and Camp's exact env_vars list.
// An older launcher path is upgraded; extra keys, edited env_vars, other
// arguments, or sub-tables are left for the user to resolve.
func refuseForeignCodexTable(existing []tomlStatement, name string, profile profiles.Profile, launchers []string, info *ownership) error {
	// The command verdict is deferred until every key is seen, so a foreign
	// key keeps its specific message and only a Camp-shaped table with an
	// unproven command is named as Camp's earlier entry.
	unproven := ""
	haveCommand, haveArgs, commandProven := false, false, false
	for _, stmt := range existing {
		if len(stmt.path) != 1 || stmt.quoted {
			return fmt.Errorf("MCP server %q already exists in config.toml with a different definition; remove or rename it before connecting Codex (existing entry left untouched)", name)
		}
		value, comment := stmt.value, stmt.comment
		switch stmt.path[0] {
		case "command":
			haveCommand = true
			command, ok := tomlStringValue(value)
			if !ok {
				return fmt.Errorf("MCP server %q already exists in config.toml with a command that is not a plain string; remove or rename it before connecting Codex (existing entry left untouched)", name)
			}
			proof, ok := commandProof(command, profile, launchers)
			if !ok {
				unproven = command
				continue
			}
			commandProven = true
			if info != nil {
				info.Proof = proof
			}
		case "args":
			haveArgs = true
			// Items may be basic or literal strings; they are parsed, not trimmed.
			if !isBridgeProfile(stmt.args) {
				return fmt.Errorf("MCP server %q already exists in config.toml with different arguments; remove or rename it before connecting Codex (existing entry left untouched)", name)
			}
			if info != nil {
				info.Profile = stmt.args[2]
			}

		case "env_vars":
			if value != `["HC_TERMINAL_ID", "HC_SOCKET", "HERDR_APP_HOME", "CAMP_CLIENT_CONFIG_DIR", "XDG_CONFIG_HOME"]` {
				return fmt.Errorf("MCP server %q already exists in config.toml with edited env_vars; remove or rename it before connecting Codex (existing entry left untouched)", name)
			}
		case "enabled":
			// Only the documented disabled state is Camp's to keep; an inline
			// comment on that line is the user's and travels with it.
			if value != "false" {
				return fmt.Errorf("MCP server %q already exists in config.toml with a different definition; remove or rename it before connecting Codex (existing entry left untouched)", name)
			}
			if info != nil {
				info.Disabled = true
				info.DisabledComment = comment
			}
		default:
			return fmt.Errorf("MCP server %q already exists in config.toml with a different definition; remove or rename it before connecting Codex (existing entry left untouched)", name)
		}
	}
	if len(existing) > 0 && (!haveCommand || !haveArgs) {
		return fmt.Errorf("MCP server %q already exists in config.toml with a different definition; remove or rename it before connecting Codex (existing entry left untouched)", name)
	}
	// A command key that is present but not proven — including an empty
	// value — is not ownership.
	if haveCommand && !commandProven {
		return unprovenCampEntryError(" in config.toml", name, unproven)
	}
	return nil
}

// isBridgeProfile reports whether parsed TOML string items are the bridge
// arguments for some profile: ["bridge", "--profile", "<name>"].
func isBridgeProfile(items []string) bool {
	return len(items) == 3 && items[0] == "bridge" && items[1] == "--profile" && items[2] != ""
}

// tomlStringValue accepts exactly one complete basic or literal string.
func tomlStringValue(raw string) (string, bool) {
	p := tomlScan{s: strings.TrimSpace(raw)}
	if p.done() || (p.s[0] != '"' && p.s[0] != '\'') || !p.stringValue() || !p.done() {
		return "", false
	}
	return decodeTOMLString(p.s)
}

func disabledCommentSuffix(comment string) string {
	if comment == "" {
		return ""
	}
	return " " + comment
}

// CodexConfigured reports whether a Codex configuration on this machine
// carries the Camp bridge entry written for this profile: the exact launcher
// and the exact `bridge --profile <name>` arguments inside one MCP server
// table. Doctor uses it only to decide whether the approval hint applies; the
// file never proves a live connection. Ambiguous files (multiline strings,
// quoted table names) and entries for other profiles count as not configured.
// Both the user-level and the current project configuration are checked.
func CodexConfigured(p profiles.Profile) bool {
	if p.Launcher == "" || p.Name == "" || strings.ContainsAny(p.Launcher+p.Name, "\"\r\n") {
		return false
	}
	cwd, _ := os.Getwd()
	for _, scope := range []Scope{{}, {Project: true, Root: cwd}} {
		if scope.Project && scope.Root == "" {
			continue
		}
		locations, err := installLocations(Codex, scope)
		if err != nil {
			continue
		}
		raw, err := readInstallTarget(locations.config)
		if err != nil || strings.Contains(string(raw), `"""`) || strings.Contains(string(raw), "'''") {
			continue
		}
		if codexConfigHasBridge(string(raw), p) {
			return true
		}
	}
	return false
}

// codexConfigHasBridge scans server tables one section at a time; a server
// table is a header exactly one dot below mcp_servers. Only active
// assignments count: a line must be exactly the `command = "…"` or
// `args = […]` line Camp writes, never a comment or a value that merely
// contains the text.
func codexConfigHasBridge(text string, p profiles.Profile) bool {
	command := fmt.Sprintf("command = %q", p.Launcher)
	args := fmt.Sprintf("args = [%q, %q, %q]", "bridge", "--profile", p.Name)
	server, hasCommand, hasArgs := "", false, false
	check := func() bool {
		if !strings.HasPrefix(server, "mcp_servers.") || strings.ContainsAny(server, "\"'") {
			return false
		}
		if strings.Contains(strings.TrimPrefix(server, "mcp_servers."), ".") {
			return false
		}
		return hasCommand && hasArgs
	}
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			if check() {
				return true
			}
			end := strings.Index(trim, "]")
			server = ""
			if end > 0 {
				server = strings.TrimSpace(trim[1:end])
			}
			hasCommand, hasArgs = false, false
			continue
		}
		if strings.HasPrefix(trim, "#") {
			continue
		}
		if trim == command {
			hasCommand = true
		}
		if trim == args {
			hasArgs = true
		}
	}
	return check()
}
