package clients

import (
	"regexp"
	"strings"
)

var (
	atxHeading    = regexp.MustCompile(`^#{1,6}([ \t]|$)`)
	setextLine    = regexp.MustCompile(`^(?:=+|-+)[ \t]*$`)
	listItem      = regexp.MustCompile(`^([-+*]|[0-9]{1,9}[.)])([ \t]+|$)`)
	thematicBreak = regexp.MustCompile(`^(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$`)
)

// Markdown indentation uses four-column tab stops, including after a list marker.
func skipIndent(text string, column int) (string, int) {
	for len(text) > 0 {
		switch text[0] {
		case ' ':
			column++
		case '\t':
			column += 4 - column%4
		default:
			return text, column
		}
		text = text[1:]
	}
	return text, column
}

type markdownBlock struct {
	fence     string
	paragraph bool
}

// scan consumes one line relative to its container. An indented code block
// cannot interrupt a paragraph. A fence can, even without a blank line.
func (b *markdownBlock) scan(text string, indent int) {
	if text == "" {
		b.paragraph = false
		return
	}
	if indent > 3 {
		return
	}
	if b.fence != "" {
		if strings.HasPrefix(text, b.fence) && strings.TrimLeft(text[len(b.fence):], b.fence[:1]) == "" {
			b.fence = ""
		}
		return
	}
	if text[0] == '~' || text[0] == '`' {
		n := 1
		for n < len(text) && text[n] == text[0] {
			n++
		}
		if n >= 3 && (text[0] != '`' || !strings.Contains(text[n:], "`")) {
			b.fence = text[:n]
			b.paragraph = false
			return
		}
	}
	b.paragraph = text[0] != '>' && !atxHeading.MatchString(text) && !thematicBreak.MatchString(text) &&
		!(b.paragraph && setextLine.MatchString(text)) && !strings.HasPrefix(text, "<!--")
}

// startListItem returns the continuation indent and the first block in
// the item. Zero indent means this line does not start a list.
func startListItem(text string, indent int, interrupt bool) (int, markdownBlock, bool) {
	item := listItem.FindStringSubmatch(text)
	if item == nil || thematicBreak.MatchString(text) {
		return 0, markdownBlock{}, false
	}
	marker := item[1]
	end := indent + len(marker)
	body, column := skipIndent(text[len(marker):], end)
	// Only nonempty bullets and ordered items starting at 1 can
	// interrupt a top-level paragraph.
	if interrupt && (body == "" || len(marker) > 1 && marker != "1." && marker != "1)") {
		return 0, markdownBlock{}, false
	}
	if body == "" {
		return end + 1, markdownBlock{}, true
	}
	// Five or more columns start indented code inside the item.
	content := column
	if column-end > 4 {
		content = end + 1
	}
	var block markdownBlock
	block.scan(body, column-content)
	return content, block, false
}

// inCodeFence checks a column-zero insertion point. A list's local fence
// ends on dedent, so it can never contain that position or close a fence
// in the outer document. Only paragraph text can continue without indentation.
func inCodeFence(prefix string) bool {
	var block markdownBlock
	var listIndent int
	var emptyItem bool
	prefix = strings.TrimPrefix(prefix, "\ufeff")
	prefix = strings.ReplaceAll(strings.ReplaceAll(prefix, "\r\n", "\n"), "\r", "\n")
	for line := range strings.Lines(prefix) {
		text, indent := skipIndent(strings.TrimRight(line, " \t\n"), 0)
		if text == "" {
			if emptyItem {
				listIndent = 0
			}
			block.paragraph = false
			continue
		}
		emptyItem = false
		if listIndent > 0 && indent >= listIndent {
			block.scan(text, indent-listIndent)
			continue
		}
		if indent > 3 || (listIndent == 0 && block.fence != "") {
			block.scan(text, indent)
			continue
		}
		interrupt := listIndent == 0 && block.paragraph
		if width, first, empty := startListItem(text, indent, interrupt); width > 0 {
			listIndent, block, emptyItem = width, first, empty
			continue
		}

		if listIndent > 0 {
			var outer markdownBlock
			outer.scan(text, indent)
			if block.paragraph && outer.paragraph {
				continue // lazy continuation of the list paragraph
			}
			listIndent = 0
			block = outer
		} else {
			block.scan(text, indent)
		}
	}
	return listIndent == 0 && block.fence != ""
}
