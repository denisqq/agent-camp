package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

const blockStart = "<!-- camp:bootstrap:start -->"
const blockEnd = "<!-- camp:bootstrap:end -->"
const hookOwner = "Camp workflow"
const legacyHookOwner = "Camp project workflow"

// FileEdit describes a destination and its Camp-owned additions in previews.
// Merge indicates that existing contents are preserved during installation.
type FileEdit struct {
	Path    string      `json:"path"`
	Content string      `json:"content"`
	Mode    os.FileMode `json:"-"`
	Merge   bool        `json:"merge"`
	before  []byte
	preview string
	root    string
}

type installation struct {
	files  []FileEdit
	result InstallResult
}

// Preview validates all target files and returns the edits without writing them.
func Preview(client Client, scope Scope, profile profiles.Profile, serverName string) ([]FileEdit, InstallResult, error) {
	plan, err := prepareInstall(client, scope, profile, serverName)
	if err != nil {
		return nil, InstallResult{}, err
	}
	// Each renderer also ran on empty input, so the preview contains only
	// Camp-owned additions and never private settings from the existing file.
	files := make([]FileEdit, 0, len(plan.files))
	for _, edit := range plan.files {
		edit.Content = edit.preview
		edit.before, edit.root, edit.preview = nil, "", ""
		files = append(files, edit)
	}
	return files, plan.result, nil
}

func defaultServerName(name string) string {
	if name == "" {
		return "agent-camp"
	}
	return name
}

// mergeZCodeServer adds the Camp entry under the nested "mcp.servers" key of a
// ZCode configuration, keeping every other setting of the file.
func mergeZCodeServer(old []byte, name string, profile profiles.Profile) ([]byte, error) {
	doc, err := jsonObject(old)
	if err != nil {
		return nil, err
	}
	mcp, err := objectField(doc, "mcp")
	if err != nil {
		return nil, err
	}
	servers, err := objectField(mcp, "servers")
	if err != nil {
		return nil, err
	}
	servers[name] = zcodeServerEntry(profile)
	mcp["servers"] = servers
	doc["mcp"] = mcp
	return marshalConfig(doc)
}

// zcodeAgentsMCPWouldBeHidden reports whether adding a Camp server would make
// ZCode stop loading the .agents/mcp.json of the same scope: ZCode ignores that
// file entirely once the .zcode configuration of the scope holds any server.
func zcodeAgentsMCPWouldBeHidden(config installTarget) (bool, error) {
	current, err := readInstallTarget(config)
	if err != nil {
		return false, err
	}
	if len(current) > 0 {
		if doc, err := jsonObject(current); err == nil {
			if mcp, ok := doc["mcp"].(map[string]any); ok {
				if servers, ok := mcp["servers"].(map[string]any); ok && len(servers) > 0 {
					return false, nil
				}
			}
		}
		// An unreadable ZCode configuration fails later in its renderer.
	}
	shared, err := readInstallTarget(installTarget{config.root, ".agents/mcp.json"})
	if err != nil || len(shared) == 0 {
		return false, err
	}
	// A malformed shared file is not Camp's to judge; ZCode cannot load it either way.
	doc, err := jsonObject(shared)
	if err != nil {
		return false, nil
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	return ok && len(servers) > 0, nil
}

func prepareInstall(client Client, scope Scope, profile profiles.Profile, name string) (installation, error) {
	var plan installation
	if err := profile.Validate(); err != nil {
		return plan, err
	}
	name = defaultServerName(name)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(name) {
		return plan, fmt.Errorf("invalid server name %q", name)
	}
	if strings.ContainsAny(profile.Launcher, "\r\n\x00") {
		return plan, fmt.Errorf("launcher contains control characters")
	}
	// ZCode's documentation does not say whether ${...} in MCP values is
	// expanded. Refuse rather than write a launcher that could change silently.
	if client == ZCode && (strings.Contains(profile.Launcher, "$") || strings.Contains(profile.Name, "$")) {
		return plan, fmt.Errorf("ZCode does not document $... handling in MCP configuration values; use a launcher path and profile name without dollar signs")
	}
	if client == ClaudeDesktop {
		result, err := installClaudeDesktop(profile, name)
		result.BootstrapMode = "manual"
		result.Detail += "\nAdd these client-wide instructions manually:\n" + guide.Bootstrap
		plan.result = result
		return plan, err
	}
	locations, err := installLocations(client, scope)
	if err != nil {
		return plan, err
	}
	launchers, err := registeredLaunchers()
	if err != nil {
		return installation{}, err
	}
	if scope.previousLauncher != "" {
		launchers = append(launchers, scope.previousLauncher)
	}
	note := ""
	if client == ZCode {
		hidden, err := zcodeAgentsMCPWouldBeHidden(locations.config)
		if err != nil {
			return plan, err
		}
		if hidden {
			return plan, fmt.Errorf("ZCode ignores the .agents/mcp.json of this scope once its .zcode configuration holds an MCP server; merge that file into the ZCode configuration first, then reconnect")
		}
	}
	if err = plan.addFile(locations.config, 0600, func(old []byte) ([]byte, error) {
		if nativeClient(client) {
			return mergeNativeServerInfo(old, client, name, profile, launchers, &note)
		}
		if client == Codex {
			return mergeCodexServerInfo(old, name, profile, launchers, &note)
		}
		if client == ZCode {
			return mergeZCodeServer(old, name, profile)
		}
		doc, err := jsonObject(old)
		if err != nil {
			return nil, err
		}
		servers, err := objectField(doc, "mcpServers")
		if err != nil {
			return nil, err
		}
		entry := bridgeServer(profile)
		if existing, exists := servers[name]; exists {
			info, err := campOwnedEntry(name, existing, genericEntryShape(), profile, launchers)
			if err != nil {
				return nil, err
			}
			entry = carryDisabled(entry, genericEntryShape(), info)
			note = ownershipNote(info, genericEntryShape(), profile)
		}
		servers[name] = entry
		doc["mcpServers"] = servers
		return marshalConfig(doc)
	}); err != nil {
		return installation{}, err
	}
	if err = plan.addFile(locations.skill, 0644, func(old []byte) ([]byte, error) {
		// Only replace a file Camp itself owns (its current or earlier skill).
		// A foreign file with the same path is left untouched.
		if old != nil && string(old) != guide.Markdown && !campOwnedSkill(old) {
			return nil, fmt.Errorf("an unowned skill file already exists at this path; leaving it untouched")
		}
		return []byte(guide.Markdown), nil
	}); err != nil {
		return installation{}, err
	}
	mode := "hook"
	switch client {
	case Codex, Hermes, Gemini, OpenCode, OpenCodeV2, ZCode:
		target := locations.bootstrap
		if client == Codex {
			target, err = effectiveInstructionTarget(target, scope.Project)
			if err != nil {
				return installation{}, err
			}
		}
		if err = plan.addFile(target, 0644, func(old []byte) ([]byte, error) {
			return mergeManagedBlock(old, []byte(guide.Bootstrap))
		}); err != nil {
			return installation{}, err
		}
		mode = "user-rule"
		if scope.Project {
			mode = "project-rule"
		}
	case ClaudeCode:
		if err = plan.addFile(locations.bootstrap, 0600, func(old []byte) ([]byte, error) { return mergeClaudeHook(old, profile.Launcher) }); err != nil {
			return installation{}, err
		}
	case Cursor:
		if scope.Project {
			if err = plan.addFile(locations.bootstrap, 0644, cursorProjectRule); err != nil {
				return installation{}, err
			}
			mode = "project-rule"
		} else {
			script := cursorBootstrapScript(profile.Launcher)
			if err = plan.addFile(locations.script, 0700, func(old []byte) ([]byte, error) {
				if len(old) > 0 && !strings.HasPrefix(string(old), cursorScriptMarker()) {
					return nil, fmt.Errorf("unowned Camp hook script exists; leaving it untouched")
				}
				return []byte(script), nil
			}); err != nil {
				return installation{}, err
			}
			scriptRoot, err := canonicalInstallRoot(locations.script.root)
			if err != nil {
				return installation{}, err
			}
			command := cursorHookCommand(filepath.Join(scriptRoot, locations.script.rel))
			if err = plan.addFile(locations.bootstrap, 0600, func(old []byte) ([]byte, error) { return mergeCursorHook(old, command) }); err != nil {
				return installation{}, err
			}
		}
	}
	action := "Reload the client"
	switch client {
	case Codex:
		action = "Start a new Codex session"
	case Hermes:
		action = "Start a new Hermes session"
	}
	detail := fmt.Sprintf("%s to load Camp and its startup instructions; no project directory is required. Generated files do not verify a live connection.", action)
	if scope.Project {
		detail = fmt.Sprintf("%s and trust this project to load its Camp integration. Generated files do not verify a live connection.", action)
	}
	if client == ZCode {
		detail = "Start a new ZCode task, or send /reload in an open task, to load Camp and its startup instructions; Settings → MCP Servers lists agent-camp. Generated files do not verify a live connection."
		if scope.Project {
			detail = "Start a new ZCode task in this workspace, or send /reload in an open one. ZCode connects workspace MCP servers only after you trust agent-camp under Settings → MCP Servers. Generated files do not verify a live connection."
		}
	}
	if note != "" {
		detail += " " + note
	}
	plan.result = InstallResult{State: "pending-reload", BootstrapMode: mode, Detail: detail}
	if client == Codex {
		plan.result.Hint = CodexApprovalHint
	}
	for _, file := range plan.files {
		plan.result.Files = append(plan.result.Files, file.Path)
	}
	return plan, nil
}
