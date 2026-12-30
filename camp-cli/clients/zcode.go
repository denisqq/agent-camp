package clients

import (
	"encoding/json"
	"fmt"
	"os"
)

// ZCode ignores the entire .agents fallback once a scope has a native server.
// Check both scopes, but only install into the user's configuration.
func zcodePrecedence(config FileEdit, name string) (string, error) {
	user, err := zcodeServerMap(config.before, "mcp", "servers")
	if err != nil {
		return "", err
	}
	if len(user) == 0 {
		fallback, err := zcodeServersAt(installTarget{config.root, ".agents/mcp.json"}, "mcpServers")
		if err != nil {
			return "", fmt.Errorf("check and merge ~/.agents/mcp.json into the ZCode configuration first: %w", err)
		}
		if len(fallback) > 0 {
			return "", fmt.Errorf("adding the first ZCode server would hide ~/.agents/mcp.json. Please merge its servers into ~/.zcode/cli/config.json first")
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	// Getwd can report the shell's logical PWD, including symlinks.
	cwd, err = canonicalInstallRoot(cwd)
	if err != nil {
		return "", err
	}
	if config.root == cwd {
		return "", nil
	}
	project, err := zcodeServersAt(installTarget{cwd, ".zcode/config.json"}, "mcp", "servers")
	if err != nil {
		return "", err
	}
	if len(project) == 0 {
		project, err = zcodeServersAt(installTarget{cwd, ".agents/mcp.json"}, "mcpServers")
		if err != nil {
			return "", err
		}
	}
	if _, exists := project[name]; exists {
		return fmt.Sprintf("The current project's server %q overrides this user entry.", name), nil
	}
	return "", nil
}

func zcodeServersAt(target installTarget, keys ...string) (map[string]any, error) {
	body, err := readInstallTarget(target)
	if err != nil || body == nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("invalid JSON in %s", target.rel)
	}
	servers, err := zcodeServerMap(body, keys...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", target.rel, err)
	}
	return servers, nil
}

func zcodeServerMap(body []byte, keys ...string) (map[string]any, error) {
	doc, err := jsonObject(body)
	for _, key := range keys {
		if err != nil {
			break
		}
		doc, err = objectField(doc, key)
	}
	return doc, err
}
