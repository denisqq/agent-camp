package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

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

const windsurfGlobalRulesLimit = 6000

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
	if client == Windsurf {
		if !filepath.IsAbs(profile.Launcher) {
			return plan, fmt.Errorf("Windsurf requires an absolute launcher path")
		}
		if strings.Contains(profile.Launcher, "$") || strings.Contains(profile.Name, "$") {
			return plan, fmt.Errorf("Windsurf expands $... expressions in MCP configuration values. Use a launcher path and profile name without dollar signs")
		}
	}
	if client == ZCode && !filepath.IsAbs(profile.Launcher) {
		return plan, fmt.Errorf("ZCode requires an absolute launcher path")
	}
	// ZCode's documentation does not say whether ${...} in MCP values is
	// expanded. Refuse rather than write a launcher that could change silently.
	if client == ZCode && (strings.Contains(profile.Launcher, "$") || strings.Contains(profile.Name, "$")) {
		return plan, fmt.Errorf("ZCode does not document $... handling in MCP configuration values; use a launcher path and profile name without dollar signs")
	}
	// Cline's documentation does not say whether ${...} in MCP values is
	// expanded. Refuse rather than write a launcher that could change silently.
	if client == Cline && (strings.Contains(profile.Launcher, "$") || strings.Contains(profile.Name, "$")) {
		return plan, fmt.Errorf("Cline does not document $... handling in MCP configuration values; use a launcher path and profile name without dollar signs")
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
	if err = plan.addFile(locations.config, 0600, func(old []byte) ([]byte, error) {
		if nativeClient(client) {
			return mergeNativeServerInfo(old, client, name, profile, launchers, &note)
		}
		if client == Codex {
			return mergeCodexServerInfo(old, name, profile, launchers, &note)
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
		shape := genericEntryShape()
		if client == Cline {
			entry = clineServerEntry(profile)
			shape = clineEntryShape()
		}
		if existing, exists := servers[name]; exists {
			info, err := campOwnedEntry(name, existing, shape, profile, launchers)
			if err != nil {
				return nil, err
			}
			entry = carryDisabled(entry, shape, info)
			note = ownershipNote(info, shape, profile)
		}
		servers[name] = entry
		doc["mcpServers"] = servers
		return marshalConfig(doc)
	}); err != nil {
		return installation{}, err
	}
	// The first edit holds the exact config bytes used to render the server.
	// Reopening the file here can select a different fallback during an edit.
	var warning string
	if client == ZCode {
		warning, err = zcodePrecedence(plan.files[0], name)
		if err != nil {
			return plan, err
		}
	}
	skillDisabled := false
	if err = plan.addFile(locations.skill, 0644, func(old []byte) ([]byte, error) {
		// Only replace a file Camp itself owns (its current or earlier skill).
		// A foreign file with the same path is left untouched.
		if old != nil && string(old) != guide.Markdown && !campOwnedSkill(old) {
			return nil, fmt.Errorf("an unowned skill file already exists at this path; leaving it untouched")
		}
		if client == Cline {
			body, disabled, err := clineSkillContent(old)
			// addFile renders again with nil to build the private preview.
			if old != nil {
				skillDisabled = disabled
			}
			return body, err
		}
		return []byte(guide.Markdown), nil
	}); err != nil {
		return installation{}, err
	}
	mode := "hook"
	switch client {
	case Codex, Hermes, Gemini, OpenCode, OpenCodeV2, ZCode, Windsurf, Cline:
		target := locations.bootstrap
		if client == Codex {
			target, err = effectiveInstructionTarget(target, scope.Project)
			if err != nil {
				return installation{}, err
			}
		}
		render := func(old []byte) ([]byte, error) { return mergeManagedBlock(old, []byte(guide.Bootstrap)) }
		if client == Cline {
			// The rule file carries Camp's own name in Cline's global rules
			// directory; a file with that name and no Camp markers is the
			// user's rule, not ours to edit.
			render = func(old []byte) ([]byte, error) {
				if strings.TrimSpace(string(old)) != "" && !strings.Contains(string(old), blockStart) {
					return nil, fmt.Errorf("a Cline rule file without Camp markers exists; leaving it untouched")
				}
				return mergeManagedBlock(old, []byte(guide.Bootstrap))
			}
		}
		if err = plan.addFile(target, 0644, func(old []byte) ([]byte, error) {
			merged, err := render(old)
			if err != nil {
				return nil, err
			}
			if client == Windsurf && utf8.RuneCount(merged) > windsurfGlobalRulesLimit {
				return nil, fmt.Errorf("Windsurf limits global_rules.md to %d characters. Shorten the file before connecting", windsurfGlobalRulesLimit)
			}
			return merged, nil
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
	if client == Cline {
		detail = fmt.Sprintf("Reload the VS Code window so Cline reads cline_mcp_settings.json. Check server %q in MCP Servers and start a new task. Camp does not enable auto-approval. Generated files do not verify a live connection.", name)
		if skillDisabled {
			detail += " Kept the using-agent-camp skill disabled and deferred its update. To update it, enable the skill and reconnect."
		}
	}
	if scope.Project {
		detail = fmt.Sprintf("%s and trust this project to load its Camp integration. Generated files do not verify a live connection.", action)
	}
	if client == ZCode {
		detail = fmt.Sprintf("In ZCode, refresh Settings → MCP Servers and check the server %q. In Settings → Skills, refresh the list and check whether using-agent-camp is enabled. Start a new task. In an open task, /reload interrupts work and keeps the history. Generated files do not verify a live connection.", name)
		detail += " Same-name project servers take precedence. Only the current directory was checked."
		if warning != "" {
			detail += " " + warning
		}
	}
	if client == Windsurf {
		detail = fmt.Sprintf("In Windsurf, select Refresh MCP and check server %q. Start a fresh Cascade conversation. Verify a full restart separately. Generated files do not verify a live connection.", name)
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
