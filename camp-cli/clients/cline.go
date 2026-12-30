package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"go.yaml.in/yaml/v3"
)

// clineSkillContent runs after the shared ownership check. A disabled skill
// keeps its original bytes until the user enables it and reconnects.
func clineSkillContent(old []byte) ([]byte, bool, error) {
	if old == nil || string(old) == guide.Markdown {
		return []byte(guide.Markdown), false, nil
	}
	text := strings.ReplaceAll(string(old), "\r\n", "\n")
	header, _, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(header), &doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, false, fmt.Errorf("invalid Cline skill header")
	}
	fields := doc.Content[0].Content
	seen, disabled := false, false
	for i := 0; i < len(fields); i += 2 {
		k, v := fields[i], fields[i+1]
		if k.ShortTag() != "!!str" {
			return nil, false, fmt.Errorf("ambiguous Cline skill header key")
		}
		if k.Value != "disabled" && k.Value != "enabled" {
			continue
		}
		if seen || v.Kind != yaml.ScalarNode || v.ShortTag() != "!!bool" || (v.Value != "true" && v.Value != "false") {
			return nil, false, fmt.Errorf("use a single boolean enabled or disabled field in the Cline skill header")
		}
		seen = true
		disabled = (k.Value == "disabled") == (v.Value == "true")
	}
	if disabled {
		return old, true, nil
	}
	return []byte(guide.Markdown), false, nil
}

// CheckClineBatch runs after individual previews and before registration or
// writes. Another adapter can overwrite the same skill, or create a copy
// under ~/.agents that takes precedence over Cline's disabled global skill.
func CheckClineBatch(keys []string, scope Scope) error {
	if !slices.Contains(keys, Cline.Key) {
		return nil
	}
	cline, err := installLocations(Cline, scope)
	if err != nil {
		return err
	}
	root, err := canonicalInstallRoot(cline.skill.root)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	home, err = canonicalInstallRoot(home)
	if err != nil {
		return err
	}
	// Include both global scan roots even if CLINE_DIR is relocated.
	agents := filepath.Join(home, ".agents")
	standard := installTarget{filepath.Join(home, ".cline"), cline.skill.rel}
	visible := []string{root, agents, standard.root}
	for _, key := range keys {
		if key == "generic" || key == ClaudeDesktop.Key {
			continue
		}
		other, err := installLocations(Client{Key: key}, scope)
		if err != nil {
			return err
		}
		otherRoot, err := canonicalInstallRoot(other.skill.root)
		if err != nil {
			return err
		}
		path := filepath.Join(otherRoot, other.skill.rel)
		if !slices.ContainsFunc(visible, func(dir string) bool {
			return strings.EqualFold(path, filepath.Join(dir, cline.skill.rel))
		}) {
			continue
		}
		var targets []installTarget
		if key != Cline.Key {
			targets = append(targets, cline.skill, other.skill)
		}
		// Even Cline itself can write the higher-priority copy when
		// CLINE_DIR points at ~/.agents. Check the original global skill.
		if strings.EqualFold(path, filepath.Join(agents, cline.skill.rel)) && !strings.EqualFold(root, standard.root) {
			targets = append(targets, standard)
		}
		for _, target := range targets {
			old, err := readInstallTarget(target)
			if err != nil {
				return err
			}
			if old == nil {
				continue
			}
			if !campOwnedSkill(old) {
				return fmt.Errorf("unowned skill in Cline batch")
			}
			_, disabled, err := clineSkillContent(old)
			if err != nil {
				return err
			}
			if disabled {
				return fmt.Errorf("%s would overwrite or shadow a disabled Cline skill; omit %s or enable the skill before reconnecting", key, key)
			}
		}
	}
	return nil
}
