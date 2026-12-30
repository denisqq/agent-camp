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

// inCodeFence checks a column-zero insertion point. A local fence ends
// when its list indentation or quote prefix disappears. Only paragraph
// text can continue without the prefix.
func inCodeFence(prefix string) bool {
	prefix = strings.TrimPrefix(prefix, "\ufeff")
	prefix = strings.ReplaceAll(strings.ReplaceAll(prefix, "\r\n", "\n"), "\r", "\n")
	inside, ambiguous := scanFences(prefix, false)
	if inside || !ambiguous {
		return inside
	}
	// Some readers apply paragraph interruption rules to a list after
	// indented code. A local fence can then become a top-level example.
	// Check the actual marker in both readings: a later line may have
	// closed the example in both.
	inside, _ = scanFences(prefix, true)
	return inside
}

func scanFences(prefix string, interruptAfterCode bool) (inside, ambiguous bool) {
	var block markdownBlock
	var listIndent int
	var emptyItem, quoted, indentedCode bool
	for line := range strings.Lines(prefix) {
		text, indent := skipIndent(strings.TrimRight(line, " \t\n"), 0)
		if text == "" {
			if quoted {
				quoted = false
				block = markdownBlock{}
			}
			if emptyItem {
				listIndent = 0
			}
			block.paragraph = false
			continue
		}
		emptyItem = false
		// Blank lines alone do not end an indented code block.
		afterCode := indentedCode
		indentedCode = indent > 3 && !quoted && listIndent == 0 && !block.paragraph && block.fence == ""
		if listIndent > 0 && indent >= listIndent {
			block.scan(text, indent-listIndent)
			continue
		}
		if indent > 3 || (!quoted && listIndent == 0 && block.fence != "") {
			block.scan(text, indent)
			continue
		}
		if text[0] == '>' {
			if !quoted {
				block = markdownBlock{}
				quoted = true
				listIndent = 0
			}
			// The quote marker absorbs one optional column of padding.
			body, column := skipIndent(text[1:], indent+1)
			block.scan(body, max(0, column-indent-2))
			continue
		}
		interrupt := !quoted && listIndent == 0 && (block.paragraph || (afterCode && interruptAfterCode))
		if width, first, empty := startListItem(text, indent, interrupt); width > 0 {
			if afterCode && !interruptAfterCode && !ambiguous {
				other, _, _ := startListItem(text, indent, true)
				ambiguous = other == 0
			}
			quoted = false
			listIndent, block, emptyItem = width, first, empty
			continue
		}

		if quoted || listIndent > 0 {
			var outer markdownBlock
			outer.scan(text, indent)
			if block.paragraph && outer.paragraph {
				continue // lazy continuation of the list or quote paragraph
			}
			quoted = false
			listIndent = 0
			block = outer
		} else {
			block.scan(text, indent)
		}
	}
	return !quoted && listIndent == 0 && block.fence != "", ambiguous
}
