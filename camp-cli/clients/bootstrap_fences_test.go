package clients

import (
	"strings"
	"testing"
)

func TestManagedBlockFenceBoundaries(t *testing.T) {
	const pair = blockStart + "\nold\n" + blockEnd
	for _, tc := range []struct {
		name, before string
		inside       bool
	}{
		{"unclosed", "```markdown\nsample", true},
		{"tilde info", "~~~info `code`\n", true},
		{"invalid backtick info", "```info `code`\n", false},
		{"short close", "````md\n```\n", true},
		{"different close", "~~~\n```\n", true},
		{"text on close", "~~~\n~~~ x\n", true},
		{"longer close", "   ~~~\n ~~~~~ \t\n", false},
		{"indented code", "    ~~~\n", false},
		{"ambiguous ordered item", "    code\n2. next\n   ~~~md\n", true},
		{"ambiguous empty item", "\tcode\n\n-\n  ```md\n", true},
		{"ambiguous after blank lines", "    code\r\n\r\n\r\n0) next\r\n   ~~~md\r\n", true},
		{"outer fence after ambiguous item", "    code\n2. next\n   ~~~md\n~~~\n", true},
		{"closed in both readings", "    code\n2. next\n   ~~~md\n   ~~~\n", false},
		{"ordinary numbered item after code", "    code\n1. next\n   ~~~md\n", false},
		{"ordinary bullet after code", "    code\n- next\n  ~~~md\n", false},
		{"heading separates code and list", "    code\n# Title\n2. next\n   ~~~md\n", false},
		{"indent inside fence", "~~~\n    code\n~~~\n2. next\n   ~~~md\n", false},
		{"indent inside list", "- text\n    code\n2. next\n   ~~~md\n", false},
		{"tab", "\t~~~\n", false},
		{"BOM", "\ufeff```md\r\ntext\r\n", true},
		{"closed CRLF", "\ufeff```md\r\n```\r\n", false},
		{"quote", "> ~~~\n> text\n", false},
		{"after quote", "> quote\n  ~~~\n", true},
		{"paragraph after quote", "> quote\n\ncontinued\n2. next\n   ~~~\n", true},
		{"paragraph after quoted heading", "> # title\ncontinued\n2. next\n   ~~~\n", true},
		{"paragraph after quoted code", "> ~~~md\n> text\ncontinued\n2. next\n   ~~~\n", true},
		{"paragraph after indented quote code", ">     code\ncontinued\n-\n  ~~~\n", true},
		{"paragraph after empty quote", ">\ncontinued\n-\n  ~~~\n", true},
		{"quoted fence with blank line", "> ~~~\n\n~~~\n", true},
		{"list", "- ~~~\n  example\n", false},
		{"list continuation", "- text\n\n  ~~~\n  code\n", false},
		{"prose after list", "- text\n\ncontinued\n  ~~~\n", true},
		{"heading after list", "- text\n# heading\n  ~~~\n", true},
		{"prose after list code", "-     code\ncontinued\n  ~~~\n", true},
		{"prose after list fence", "- text\n  ~~~\ncontinued\n  ~~~\n", true},
		{"rule after list", "- text\n---\n  ~~~\n", true},
		{"closed list", "- text\n\n  ~~~\n  code\n  ~~~\n", false},
		{"after list", "- text\n\n~~~\n", true},
		{"after numbered list", "1. text\n\n  ~~~\n", true},
		{"number in paragraph", "Paragraph\n2. example\n\n   ~~~\n", true},
		{"number after paragraph", "Paragraph\n\n2. example\n\n   ~~~\n", false},
		{"one interrupts paragraph", "Paragraph\n1. example\n\n   ~~~\n", false},
		{"empty bullet", "-\n  ~~~\n", false},
		{"empty bullet CRLF", "-\r\n  ~~~\r\n", false},
		{"empty bullet then blank", "-\n\n  ~~~\n", true},
		{"new fence after empty bullet", "-\n  ~~~\n~~~\n", true},
		{"empty bullet after heading", "## Example\n-\n  ~~~\n~~~\n", true},
		{"empty heading", "######\n-\n  ~~~\n", false},
		{"heading with tab", "###\tExample\n-\n  ~~~\n", false},
		{"hash in paragraph", "##Example\n-\n  ~~~\n", true},
		{"too many hashes", "####### Example\n-\n  ~~~\n", true},
		{"horizontal rule", "---\n~~~\n---\n", true},
		{"spaced thematic break", "- - -\n\n  ~~~\n", true},
		{"setext heading", "title\n-\n\n  ~~~\n", true},
		{"tab after list marker", "-\titem\n\n  ~~~\n", true},
		{"bare CR line break", "before\r~~~\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, replace := range []bool{false, true} {
				old := tc.before
				if replace {
					old = strings.TrimSuffix(old, "\n") + "\n" + pair + "\n# After"
				}
				got, err := mergeManagedBlock([]byte(old), []byte("new"))
				if tc.inside {
					if err == nil {
						t.Errorf("replace=%t: accepted a fenced instruction block", replace)
					}
					continue
				}
				if err != nil {
					t.Errorf("replace=%t: %v", replace, err)
					continue
				}
				want := strings.TrimSuffix(old, "\n") + "\n\n" + blockStart + "\nnew\n" + blockEnd + "\n"
				if replace {
					want = strings.Replace(old, pair, blockStart+"\nnew\n"+blockEnd, 1)
				}
				if string(got) != want {
					t.Errorf("replace=%t: unexpected update %q", replace, got)
				}
			}
		})
	}
}

func TestManagedBlockAfterListFence(t *testing.T) {
	const pair = blockStart + "\noriginal\n" + blockEnd
	for name, prefix := range map[string]string{
		"lazy continuation":        "- text\ncontinued\n  ",
		"ordered list after quote": "> Note\ncontinued\n2. next\n   ",
		"empty bullet after quote": "> Note\ncontinued\n-\n  ",
		"multiline quote":          "  >Note\n  > more\ncontinued\n  again\n2. next\n   ",
		"after rule":               "---\n2. item\n   ",
		"after setext":             "Title\n===\n2. item\n   ",
		"indented code":            "-     code\n  ",
		"mixed padding":            "- \t  code\n  ",
	} {
		t.Run(name, func(t *testing.T) {
			for _, fence := range []string{"~~~", "```"} {
				local := prefix + fence + "md\n"
				outer := local + fence + "\n"
				// A column-zero marker is outside a list, even when the
				// list's own code example has no closing delimiter.
				for _, old := range []string{local, local + pair} {
					got, err := mergeManagedBlock([]byte(old), []byte("new"))
					if err != nil || !strings.HasPrefix(string(got), local) || !strings.Contains(string(got), blockStart+"\nnew\n"+blockEnd) {
						t.Errorf("valid update after %q: %v, got %q", old, err, got)
					}
				}
				for _, old := range []string{
					outer,
					outer + pair + "\n" + fence,
					outer + blockStart + "\n" + fence + "\n" + blockEnd,
					blockStart + "\n" + outer + blockEnd + "\n" + fence,
				} {
					if _, err := mergeManagedBlock([]byte(old), []byte("new")); err == nil {
						t.Errorf("accepted top-level code example %q", old)
					}
				}
			}
		})
	}
}

func TestManagedBlockChecksOriginalPositions(t *testing.T) {
	for name, old := range map[string]string{
		"start inside":  "~~~\n" + blockStart + "\nkeep\n~~~\n" + blockEnd,
		"end inside":    blockStart + "\nkeep\n~~~\n" + blockEnd + "\n~~~",
		"both inside":   "~~~\n" + blockStart + "\nkeep\n" + blockEnd + "\n~~~",
		"ambiguous end": blockStart + "\nkeep\n\n    code\n2. next\n   ~~~md\n" + blockEnd,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := mergeManagedBlock([]byte(old), []byte("new")); err == nil {
				t.Fatal("overwrote a marker inside an example")
			}
		})
	}
}

func TestCursorProjectRuleSeparatesFrontmatter(t *testing.T) {
	const header = "\ufeff---\r\nalwaysApply: false\r\ndescription: |\r\n  ~~~text\r\n---\r\n"
	const pair = blockStart + "\nold\n" + blockEnd
	for _, prefix := range []string{header, header + "~~~\nexample\n~~~\n"} {
		got, err := cursorProjectRule([]byte(prefix + pair + "\nafter"))
		if err != nil || !strings.HasPrefix(string(got), prefix+blockStart) || !strings.HasSuffix(string(got), blockEnd+"\nafter") || strings.Contains(string(got), "\nold\n") {
			t.Fatalf("unexpected Cursor update: %v %q", err, got)
		}
	}
	for name, old := range map[string]string{
		"body BOM before start": header + "\ufeff" + pair,
		"within header":         "---\n" + pair + "\n---\n",
		"crosses header":        "---\n" + blockStart + "\n---\n" + blockEnd,
		"unclosed header":       "---\nalwaysApply: true\n" + pair,
		"fenced body":           header + "~~~\n" + pair + "\n~~~",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := cursorProjectRule([]byte(old)); err == nil {
				t.Fatal("unsafe Cursor update")
			}
		})
	}
}
