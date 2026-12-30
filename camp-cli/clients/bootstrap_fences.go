package clients

import (
	"regexp"
	"strings"
)

var (
	atxHeading    = regexp.MustCompile(`^#{1,6}([ \t]|$)`)
	listItem      = regexp.MustCompile(`^([-+*]|[0-9]{1,9}[.)])( +|$)`)
	thematicBreak = regexp.MustCompile(`^(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,})$`)
)

// Only short list prefixes can make a fence indented by up to three
// spaces a continuation of that item. Empty items need content on the
// very next line, and only ordered items starting at 1 interrupt prose.
func listContinuation(text string, indent int, paragraph bool) (int, bool) {
	item := listItem.FindStringSubmatch(text)
	if item == nil || thematicBreak.MatchString(text) {
		return 0, false
	}
	marker := item[1]
	empty := len(text) == len(item[0])
	if paragraph && (empty || len(marker) > 1 && marker != "1." && marker != "1)") {
		return 0, false
	}
	if empty {
		return indent + len(marker) + 1, true
	}
	if text[len(item[0])] == '\t' {
		return 0, false
	}
	return indent + len(item[0]), false
}

// inCodeFence checks a column-zero insertion point in Markdown. Only
// top-level fences can contain that position. A quoted or indented list
// example ends when control returns to the outer document.
func inCodeFence(prefix string) bool {
	var fence string
	var listIndent int
	var emptyItem, paragraph bool
	prefix = strings.TrimPrefix(prefix, "\ufeff")
	prefix = strings.ReplaceAll(strings.ReplaceAll(prefix, "\r\n", "\n"), "\r", "\n")
	for line := range strings.Lines(prefix) {
		line = strings.TrimSuffix(line, "\n")
		text := strings.TrimLeft(line, " ")
		indent := len(line) - len(text)
		if strings.Trim(text, " \t") == "" {
			paragraph = false
			if emptyItem {
				listIndent = 0
			}
			continue
		}
		emptyItem = false
		if indent > 3 || text[0] == '\t' {
			continue
		}
		if fence == "" {
			if listIndent > 0 && indent >= listIndent {
				continue
			}
			listIndent, emptyItem = listContinuation(text, indent, paragraph)
			paragraph = listIndent == 0 && text[0] != '>' && !atxHeading.MatchString(text)
			if listIndent > 0 {
				continue
			}
		}
		if text[0] != '~' && text[0] != '`' {
			continue
		}
		n := 1
		for n < len(text) && text[n] == text[0] {
			n++
		}
		if n < 3 {
			continue
		}
		if fence != "" {
			if text[0] == fence[0] && n >= len(fence) && strings.Trim(text[n:], " \t") == "" {
				fence = ""
			}
		} else if text[0] != '`' || !strings.Contains(text[n:], "`") {
			fence = text[:n]
			paragraph = false
		}
	}
	return fence != ""
}
