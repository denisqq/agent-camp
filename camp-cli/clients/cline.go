package clients

import (
	"fmt"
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
