package clients

import (
	"regexp"
	"strings"
)

var (
	listItem      = regexp.MustCompile(`^(?:[-+*]|[0-9]{1,9}[.)]) +`)
	thematicBreak = regexp.MustCompile(`^(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,})$`)
)

// inCodeFence checks a column-zero insertion point in Markdown. Only
// top-level fences can contain that position. A quoted or indented list
// example ends when control returns to the outer document.
func inCodeFence(prefix string) bool {
	var fence string
	listIndent := 0
	prefix = strings.TrimPrefix(prefix, "\ufeff")
	for line := range strings.FieldsFuncSeq(prefix, func(r rune) bool { return r == '\r' || r == '\n' }) {
		text := strings.TrimLeft(line, " ")
		indent := len(line) - len(text)
		if text == "" || indent > 3 || text[0] == '\t' {
			continue
		}
		if fence == "" {
			if listIndent > 0 && indent >= listIndent {
				continue
			}
			listIndent = 0
			// Only a nonempty item with a short space prefix can put
			// the next 0–3-space fence inside a list continuation.
			if item := listItem.FindString(text); item != "" && len(item) < len(text) &&
				indent+len(item) <= 3 && text[len(item)] != '\t' && !thematicBreak.MatchString(text) {
				listIndent = indent + len(item)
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
		}
	}
	return fence != ""
}
