package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/guide"
)

type installTarget struct{ root, rel string }
type clientLocations struct{ config, skill, bootstrap, script installTarget }

func installLocations(client Client, scope Scope) (clientLocations, error) {
	var locations clientLocations
	if nativeClient(client) {
		return nativeLocations(client, scope)
	}
	if client != ClaudeCode && client != Codex && client != Cursor && client != Copilot && client != Windsurf {
		return locations, fmt.Errorf("unknown client %q", client.Key)
	}
	root := scope.Root
	if scope.Project {
		if root == "" {
			return locations, fmt.Errorf("project scope requires a root directory")
		}
	} else {
		var err error
		root, err = os.UserHomeDir()
		if err != nil {
			return locations, err
		}
	}
	target := func(rel string) installTarget { return installTarget{root, filepath.FromSlash(rel)} }
	switch client {
	case ClaudeCode:
		locations.config = target(".mcp.json")
		locations.skill = target(".claude/skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target(".claude/settings.json")
		if !scope.Project {
			locations.config = target(".claude.json")
			if custom := os.Getenv("CLAUDE_CONFIG_DIR"); custom != "" {
				if !filepath.IsAbs(custom) {
					return locations, fmt.Errorf("CLAUDE_CONFIG_DIR must be absolute")
				}
				locations.config = installTarget{custom, ".claude.json"}
				locations.skill = installTarget{custom, filepath.Join("skills", guide.Name, "SKILL.md")}
				locations.bootstrap = installTarget{custom, "settings.json"}
			}
		}
	case Codex:
		locations.config = target(".codex/config.toml")
		locations.skill = target(".agents/skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target("AGENTS.md")
		if !scope.Project {
			locations.bootstrap = target(".codex/AGENTS.md")
			if custom := os.Getenv("CODEX_HOME"); custom != "" {
				if !filepath.IsAbs(custom) {
					return locations, fmt.Errorf("CODEX_HOME must be absolute")
				}
				locations.config = installTarget{custom, "config.toml"}
				locations.bootstrap = installTarget{custom, "AGENTS.md"}
			}
		}
	case Cursor:
		locations.config = target(".cursor/mcp.json")
		locations.skill = target(".cursor/skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target(".cursor/rules/agent-camp.mdc")
		if !scope.Project {
			locations.bootstrap = target(".cursor/hooks.json")
			extension := ".sh"
			if runtime.GOOS == "windows" {
				extension = ".ps1"
			}
			locations.script = target(".cursor/hooks/agent-camp-bootstrap" + extension)
		}
	case Copilot:
		// VS Code: workspace `.mcp.json` and `.github/` instruction/skill
		// locations; user `mcp-config.json` under $COPILOT_HOME.
		if scope.Project {
			locations.config = target(".mcp.json")
			locations.skill = target(".github/skills/" + guide.Name + "/SKILL.md")
			locations.bootstrap = target(".github/copilot-instructions.md")
			// Copilot reads AGENTS.md too. Reuse an existing project file instead
			// of creating the competing copy VS Code's guidance warns about.
			agents, err := readInstallTarget(target("AGENTS.md"))
			if err != nil {
				return locations, err
			}
			if strings.TrimSpace(string(agents)) != "" {
				locations.bootstrap = target("AGENTS.md")
			}
			break
		}
		copilotHome, err := profileRoot("COPILOT_HOME", filepath.Join(root, ".copilot"))
		if err != nil {
			return locations, err
		}
		root = copilotHome
		locations.config = target("mcp-config.json")
		locations.skill = target("skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target("copilot-instructions.md")
	case Windsurf:
		// Windsurf documents only a user-level MCP configuration; a project
		// rule without its MCP entry would instruct Cascade to use a server it
		// cannot load, so refuse project scope before any write.
		if scope.Project {
			return locations, fmt.Errorf("Windsurf MCP configuration is user-level; --project is unsupported")
		}
		root = filepath.Join(root, ".codeium", "windsurf")
		locations.config = target("mcp_config.json")
		locations.bootstrap = target("memories/global_rules.md")
	}
	return locations, nil
}

func effectiveInstructionTarget(target installTarget, project bool) (installTarget, error) {
	root, err := canonicalInstallRoot(target.root)
	if err != nil {
		return target, err
	}
	override := filepath.Join(filepath.Dir(target.rel), "AGENTS.override.md")
	path := filepath.Join(root, override)
	if err = safeInstallPath(root, path); err != nil {
		return target, err
	}
	body, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return target, err
	}
	if strings.TrimSpace(string(body)) != "" {
		target.rel = override
		return target, nil
	}
	if !project {
		return target, nil
	}
	body, err = readInstallTarget(target)
	if err != nil || body != nil {
		return target, err
	}
	// Creating AGENTS.md would hide OpenCode's existing fallback instructions.
	// Codex alone loads AGENTS.override.md, so use it without changing which
	// file other harnesses read. This also works across separate connect calls.
	for _, name := range []string{"CLAUDE.md", "CONTEXT.md"} {
		body, err := readInstallTarget(installTarget{target.root, name})
		if err != nil {
			return target, err
		}
		if body != nil {
			target.rel = override
			break
		}
	}
	return target, nil
}

// Resolve an explicitly selected root even if a custom client profile directory
// does not exist yet. Nested symlinks under the selected root remain forbidden.
func canonicalInstallRoot(root string) (string, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err == nil {
		return resolved, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	parent := filepath.Dir(absolute)
	if parent == absolute {
		return "", err
	}
	resolved, err = canonicalInstallRoot(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, filepath.Base(absolute)), nil
}

func (p *installation) addFile(target installTarget, mode os.FileMode, render func([]byte) ([]byte, error)) error {
	root, err := canonicalInstallRoot(target.root)
	if err != nil {
		return err
	}
	path := filepath.Join(root, target.rel)
	if err = safeInstallPath(root, path); err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	// This owned POSIX hook is launched directly by Cursor and needs owner execute.
	if filepath.Base(path) == "agent-camp-bootstrap.sh" {
		mode |= 0100
	}
	body, err := render(old)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	preview, err := render(nil)
	if err != nil {
		return fmt.Errorf("preview %s: %w", path, err)
	}
	merge := filepath.Base(path) != "SKILL.md" && !strings.HasPrefix(filepath.Base(path), "agent-camp-bootstrap.")
	p.files = append(p.files, FileEdit{Path: path, Content: string(body), Mode: mode, Merge: merge, before: old, preview: string(preview), root: root})
	return nil
}
