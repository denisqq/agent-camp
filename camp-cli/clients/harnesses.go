package clients

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/guide"
)

func nativeLocations(client Client, scope Scope) (clientLocations, error) {
	var locations clientLocations
	home, err := os.UserHomeDir()
	if err != nil {
		return locations, err
	}
	root := home
	if scope.Project {
		if scope.Root == "" {
			return locations, fmt.Errorf("project scope requires a root directory")
		}
		root = scope.Root
	}
	target := func(rel string) installTarget { return installTarget{root, filepath.FromSlash(rel)} }
	switch client {
	case Windsurf:
		locations.config = target(".codeium/windsurf/mcp_config.json")
		locations.skill = target(".codeium/windsurf/skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target(".codeium/windsurf/memories/global_rules.md")
	case ZCode:
		locations.config = target(".zcode/cli/config.json")
		locations.skill = target(".zcode/skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target(".zcode/AGENTS.md")
	case Hermes:
		if scope.Project {
			return locations, fmt.Errorf("Hermes MCP configuration is profile-wide; --project is unsupported")
		}
		root, err = profileRoot("HERMES_HOME", filepath.Join(home, ".hermes"))
		if err != nil {
			return locations, err
		}
		locations.config = target("config.yaml")
		locations.skill = target("skills/" + guide.Name + "/SKILL.md")
		locations.bootstrap = target("SOUL.md")
		identity, err := readInstallTarget(locations.bootstrap)
		if err != nil {
			return locations, err
		}
		if strings.TrimSpace(string(identity)) == "" {
			return locations, fmt.Errorf("initialize this Hermes profile with hermes setup first: SOUL.md is missing or empty")
		}
	case Gemini:
		if err = checkGeminiSystemSettings(); err != nil {
			return locations, err
		}
		home, err = profileRoot("GEMINI_CLI_HOME", home)
		if err != nil {
			return locations, err
		}
		if !scope.Project {
			root = home
		}
		locations.config = target(".gemini/settings.json")
		locations.skill = target(".gemini/skills/" + guide.Name + "/SKILL.md")
		filename, err := geminiContextName(locations.config)
		if err != nil {
			return locations, err
		}
		if scope.Project {
			global := installTarget{home, ".gemini/settings.json"}
			globalName, err := geminiContextName(global)
			if err != nil {
				return locations, err
			}
			local, err := readInstallTarget(locations.config)
			if err != nil {
				return locations, err
			}
			if len(local) == 0 {
				filename = globalName
			} else {
				doc, err := nativeDocument(local)
				if err != nil {
					return locations, err
				}
				context, err := objectField(doc, "context")
				if err != nil {
					return locations, err
				}
				if _, exists := context["fileName"]; !exists {
					filename = globalName
				}
			}
			locations.bootstrap = target(filename)
		} else {
			locations.bootstrap = target(".gemini/" + filename)
		}
	case OpenCode, OpenCodeV2:
		if custom := os.Getenv("OPENCODE_CONFIG"); custom != "" {
			return locations, fmt.Errorf("OPENCODE_CONFIG override requires manual configuration; unset it to install the default profile")
		}
		if os.Getenv("OPENCODE_CONFIG_CONTENT") != "" {
			return locations, fmt.Errorf("OPENCODE_CONFIG_CONTENT requires manual configuration")
		}
		if scope.Project {
			locations.config = target("opencode.jsonc")
			locations.skill = target(".opencode/skills/" + guide.Name + "/SKILL.md")
			locations.bootstrap = target("AGENTS.md")

		} else {
			configHome, err := profileRoot("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			if err != nil {
				return locations, err
			}
			root, err = profileRoot("OPENCODE_CONFIG_DIR", filepath.Join(configHome, "opencode"))
			if err != nil {
				return locations, err
			}
			locations.config = target("opencode.jsonc")
			locations.skill = target("skills/" + guide.Name + "/SKILL.md")
			locations.bootstrap = target("AGENTS.md")
		}
		if body, err := readInstallTarget(locations.bootstrap); err != nil {
			return locations, err
		} else if body == nil {
			fallbacks := []installTarget{}
			if !environmentEnabled("OPENCODE_DISABLE_CLAUDE_CODE") && !environmentEnabled("OPENCODE_DISABLE_CLAUDE_CODE_PROMPT") {
				fallback := installTarget{home, ".claude/CLAUDE.md"}
				if scope.Project {
					fallback = target("CLAUDE.md")
				}
				fallbacks = append(fallbacks, fallback)
			}
			if scope.Project {
				fallbacks = append(fallbacks, target("CONTEXT.md"))
			}
			for _, candidate := range fallbacks {
				body, err := readInstallTarget(candidate)
				if err != nil {
					return locations, err
				}
				if body != nil {
					locations.bootstrap = candidate
					break
				}
			}
		}
		// A second config may override the named server. Refuse ambiguity rather
		// than write an entry which the harness will never use.
		candidates := []string{"opencode.jsonc", "opencode.json", "config.json"}
		if scope.Project {
			candidates = []string{"opencode.jsonc", "opencode.json", ".opencode/opencode.jsonc", ".opencode/opencode.json"}
		}
		found := false
		for _, rel := range candidates {
			candidate := target(rel)
			body, err := readInstallTarget(candidate)
			if err != nil {
				return locations, err
			}
			if body == nil {
				continue
			}
			if found {
				return locations, fmt.Errorf("multiple OpenCode configuration files require manual consolidation")
			}
			locations.config = candidate
			found = true
		}
		body, err := readInstallTarget(locations.config)
		if err != nil {
			return locations, err
		}
		doc, err := nativeDocument(body)
		if err != nil {
			return locations, err
		}
		discovery, err := objectField(doc, "discovery")
		if err != nil {
			return locations, err
		}
		if discovery["global"] == false || discovery["project"] == false {
			return locations, fmt.Errorf("OpenCode instruction discovery is disabled; enable it before installing Camp")
		}
	}
	return locations, nil
}

func profileRoot(variable, fallback string) (string, error) {
	root := os.Getenv(variable)
	if root == "" {
		return fallback, nil
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("%s must be absolute", variable)
	}
	return root, nil
}

func readInstallTarget(target installTarget) ([]byte, error) {
	root, err := canonicalInstallRoot(target.root)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, target.rel)
	if err = safeInstallPath(root, path); err != nil {
		return nil, err
	}
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return body, err
}

func nativeDocument(body []byte) (map[string]any, error) {
	value, err := nativeJSON(body)
	if err != nil {
		return nil, err
	}
	value.Standardize()
	var doc map[string]any
	err = json.Unmarshal(value.Pack(), &doc)
	return doc, err
}

func geminiContextName(target installTarget) (string, error) {
	body, err := readInstallTarget(target)
	if err != nil {
		return "", err
	}
	doc, err := nativeDocument(body)
	if err != nil {
		return "", err
	}
	skills, err := objectField(doc, "skills")
	if err != nil {
		return "", err
	}
	if skills["enabled"] == false {
		return "", fmt.Errorf("Gemini skills are disabled; enable them before installing Camp")
	}
	context, err := objectField(doc, "context")
	if err != nil {
		return "", err
	}
	raw, exists := context["fileName"]
	if !exists {
		return "GEMINI.md", nil
	}
	name, ok := raw.(string)
	if !ok || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\$\r\n\x00") {
		return "", fmt.Errorf("Gemini context.fileName must be a single filename for automatic installation")
	}
	return name, nil
}

// System context settings may override both user and project files. Refuse
// unsupported policies before writing apparently configured but inert guidance.
func checkGeminiSystemSettings() error {
	base := "/etc/gemini-cli"
	switch runtime.GOOS {
	case "darwin":
		base = "/Library/Application Support/GeminiCli"
	case "windows":
		base = filepath.Join(os.Getenv("ProgramData"), "gemini-cli")
	}
	for _, spec := range []struct{ variable, file string }{
		{"GEMINI_CLI_SYSTEM_DEFAULTS_PATH", "system-defaults.json"},
		{"GEMINI_CLI_SYSTEM_SETTINGS_PATH", "settings.json"},
	} {
		path := os.Getenv(spec.variable)
		if path == "" {
			path = filepath.Join(base, spec.file)
		}
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%s must be absolute", spec.variable)
		}
		body, err := readInstallTarget(installTarget{filepath.Dir(path), filepath.Base(path)})
		if err != nil {
			return err
		}
		if body == nil {
			continue
		}
		doc, err := nativeDocument(body)
		if err != nil {
			return err
		}
		for _, key := range []string{"context", "skills", "admin"} {
			if _, exists := doc[key]; exists {
				return fmt.Errorf("system Gemini %s policy in %s requires manual Camp configuration", key, path)
			}
		}
	}
	return nil
}

func environmentEnabled(name string) bool {
	value := strings.ToLower(os.Getenv(name))
	return value == "true" || value == "1"
}
