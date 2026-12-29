package clients

import (
	"fmt"
	"strconv"
	"strings"
)

// Track decoded components separately: a.b and "a"."b" are the same
// key, while "a.b" is one component. A nil child is a value, including
// a closed inline table. Only implicit parents may later get a header.
type tomlTable struct {
	children map[string]*tomlTable
	explicit bool
	dotted   bool
}

func (t *tomlTable) define(path []string, header bool) bool {
	for i, key := range path {
		if t.children == nil {
			t.children = make(map[string]*tomlTable)
		}
		child, exists := t.children[key]
		if !header && i == len(path)-1 {
			if exists {
				return false
			}
			t.children[key] = nil
			return true
		}
		if !exists {
			child = &tomlTable{}
			t.children[key] = child
		}
		if child == nil {
			return false
		}
		if !header {
			if child.explicit {
				return false
			}
			child.dotted = true
		}
		t = child
	}
	if t.explicit || t.dotted {
		return false
	}
	t.explicit = true
	return true
}

type tomlScan struct {
	s string
	i int
}

func (p *tomlScan) rest() string { return p.s[p.i:] }

func (p *tomlScan) done() bool { return p.i >= len(p.s) }

func (p *tomlScan) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *tomlScan) byte(c byte) bool {
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}

func (p *tomlScan) word(w string) bool {
	if strings.HasPrefix(p.rest(), w) {
		p.i += len(w)
		return true
	}
	return false
}

// key parses bare keys, quoted keys and dotted keys with optional spaces.
func (p *tomlScan) key() []string {
	var path []string
	for {
		p.ws()
		start := p.i
		switch {
		case p.i < len(p.s) && (p.s[p.i] == '"' || p.s[p.i] == '\''):
			if !p.stringValue() {
				return nil
			}
			part, ok := decodeTOMLString(p.s[start:p.i])
			if !ok {
				return nil
			}
			path = append(path, part)
		case p.i < len(p.s) && isBareKeyChar(p.s[p.i]):
			for p.i < len(p.s) && isBareKeyChar(p.s[p.i]) {
				p.i++
			}
			path = append(path, p.s[start:p.i])
		default:
			return nil
		}
		p.ws()
		if p.byte('.') {
			continue
		}
		return path
	}
}

func isBareKeyChar(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// The scanner checks TOML's allowed escapes before Unquote decodes them.
func decodeTOMLString(raw string) (string, bool) {
	if raw[0] == '\'' {
		return raw[1 : len(raw)-1], true
	}
	value, err := strconv.Unquote(raw)
	return value, err == nil
}

// stringValue parses a basic or literal string that closes on this line.
func (p *tomlScan) stringValue() bool {
	quote := p.s[p.i]
	p.i++
	if quote == '\'' {
		for p.i < len(p.s) {
			if p.s[p.i] == '\n' || p.s[p.i] == '\r' {
				return false
			}
			if p.s[p.i] == '\'' {
				p.i++
				return true
			}
			p.i++
		}
		return false
	}
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case '\n', '\r':
			return false
		case '\\':
			p.i++
			if p.i >= len(p.s) {
				return false
			}
			switch p.s[p.i] {
			case 'b', 't', 'n', 'f', 'r', '"', '\\':
				p.i++
			case 'u', 'U':
				n := 4
				if p.s[p.i] == 'U' {
					n = 8
				}
				p.i++
				if p.i+n > len(p.s) {
					return false
				}
				for k := 0; k < n; k++ {
					if !isHex(p.s[p.i+k]) {
						return false
					}
				}
				p.i += n
			default:
				return false
			}
		case '"':
			p.i++
			return true
		default:
			p.i++
		}
	}
	return false
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func (p *tomlScan) value() bool {
	p.ws()
	if p.done() {
		return false
	}
	switch c := p.s[p.i]; {
	case c == '"' || c == '\'':
		return p.stringValue()
	case c == '[':
		return p.array()
	case c == '{':
		return p.inlineTable()
	case c == 't' || c == 'f':
		return p.word("true") || p.word("false")
	case c == 'i' || c == 'n':
		return p.word("inf") || p.word("nan")
	default:
		return p.numberOrDateTime()
	}
}

func (p *tomlScan) array() bool {
	p.i++ // '['
	for {
		p.arrayGap()
		if p.byte(']') {
			return true
		}
		if !p.value() {
			return false
		}
		p.arrayGap()
		if p.byte(',') {
			continue
		}
		return p.byte(']')
	}
}

// arrayGap skips whitespace, newlines and comments between array elements,
// as TOML allows; strings are never entered here. Inline tables stay on one
// line because they do not call this.
func (p *tomlScan) arrayGap() {
	for {
		p.ws()
		if !p.newline() && !p.comment() {
			return
		}
	}
}

func (p *tomlScan) inlineTable() bool {
	p.i++ // '{'
	p.ws()
	if p.byte('}') {
		return true
	}
	var fields tomlTable
	for {
		key := p.key()
		if key == nil || !fields.define(key, false) {
			return false
		}
		p.ws()
		if !p.byte('=') {
			return false
		}
		p.ws()
		if !p.value() {
			return false
		}
		p.ws()
		if p.byte(',') {
			continue
		}
		return p.byte('}')
	}
}

// numberOrDateTime parses integers, floats and date-times as TOML defines
// them on one line; anything that does not match is not confirmed.
func (p *tomlScan) numberOrDateTime() bool {
	rest := p.rest()
	// Look ahead only within this token, never into a comment or the next key.
	prefix := rest[:min(10, len(rest))]
	if end := strings.IndexAny(prefix, " \t\r\n#,]}"); end >= 0 {
		prefix = prefix[:end]
	}
	if len(prefix) >= 10 && isDigit(rest[0]) && rest[4] == '-' && rest[7] == '-' {
		return p.dateTime()
	}
	if len(prefix) >= 8 && isDigit(rest[0]) && rest[2] == ':' {
		return p.localTime()
	}
	if rest[0] == '+' || rest[0] == '-' {
		p.i++
	}
	p.ws()
	rest = p.rest()
	// inf and nan may carry a sign.
	if strings.HasPrefix(rest, "inf") || strings.HasPrefix(rest, "nan") {
		p.i += 3
		return true
	}
	switch {
	case strings.HasPrefix(rest, "0x"), strings.HasPrefix(rest, "0o"), strings.HasPrefix(rest, "0b"):
		p.i += 2
		valid := map[byte]func(byte) bool{'x': isHex, 'o': func(c byte) bool { return c >= '0' && c <= '7' }, 'b': func(c byte) bool { return c == '0' || c == '1' }}[rest[1]]
		n := 0
		for p.i < len(p.s) && (valid(p.s[p.i]) || p.s[p.i] == '_') {
			if p.s[p.i] != '_' {
				n++
			}
			p.i++
		}
		return n > 0
	}
	if !p.digits() {
		return false
	}
	if p.byte('.') {
		if !p.digits() {
			return false
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if !p.digits() {
			return false
		}
	}
	return true
}

// digits parses a decimal integer part: 0, or a non-zero digit followed by
// digits that single underscores may separate (TOML forbids leading zeros).
func (p *tomlScan) digits() bool {
	if p.done() || !isDigit(p.s[p.i]) {
		return false
	}
	if p.s[p.i] == '0' {
		p.i++
		if p.i < len(p.s) && isDigit(p.s[p.i]) {
			return false
		}
		return true
	}
	for p.i < len(p.s) && isDigit(p.s[p.i]) {
		p.i++
		if p.i < len(p.s) && p.s[p.i] == '_' {
			p.i++
			if p.i >= len(p.s) || !isDigit(p.s[p.i]) {
				return false
			}
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (p *tomlScan) dateTime() bool {
	if !p.fixed(4) || !p.byte('-') || !p.fixed(2) || !p.byte('-') || !p.fixed(2) {
		return false
	}
	rest := p.rest()
	if len(rest) >= 1 && (rest[0] == 'T' || rest[0] == 't' || rest[0] == ' ' && len(rest) > 1 && isDigit(rest[1])) {
		p.i++
		if !p.localTime() {
			return false
		}
		p.ws()
		rest = p.rest()
		if len(rest) > 0 && (rest[0] == 'Z' || rest[0] == 'z') {
			p.i++
		} else if len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
			p.i++
			if !p.fixed(2) || !p.byte(':') || !p.fixed(2) {
				return false
			}
		}
	}
	return true
}

func (p *tomlScan) localTime() bool {
	if !p.fixed(2) || !p.byte(':') || !p.fixed(2) || !p.byte(':') || !p.fixed(2) {
		return false
	}
	if p.byte('.') {
		n := 0
		for !p.done() && isDigit(p.s[p.i]) {
			p.i++
			n++
		}
		if n == 0 {
			return false
		}
	}
	return true
}

func (p *tomlScan) fixed(n int) bool {
	for k := 0; k < n; k++ {
		if p.done() || !isDigit(p.s[p.i]) {
			return false
		}
		p.i++
	}
	return true
}

// Read one statement at a time so comments and brackets in a string
// never delimit a value. The caller copies unowned text from the original.
type tomlStatement struct {
	path           []string
	header, quoted bool
	value, comment string
	args           []string
}

func (p *tomlScan) statement() (tomlStatement, error) {
	var stmt tomlStatement
	p.ws()
	if p.done() || p.comment() || p.newline() {
		return stmt, nil
	}
	invalid := fmt.Errorf("cannot confirm TOML in config.toml; file left untouched")
	stmt.header = p.byte('[')
	start := p.i
	stmt.path = p.key()
	if stmt.path == nil {
		return stmt, invalid
	}
	stmt.quoted = strings.ContainsAny(p.s[start:p.i], "\"'")
	if stmt.header {
		if !p.byte(']') {
			return stmt, invalid
		}
	} else {
		if !p.byte('=') {
			return stmt, invalid
		}
		p.ws()
		start = p.i
		if stmt.path[len(stmt.path)-1] == "args" && p.byte('[') {
			if items, ok := p.stringList(); ok {
				stmt.args = items
			} else {
				// Other settings can use the same key for a non-string
				// array. Only a parsed string list can prove ownership.
				p.i = start
			}
		}
		if p.i == start && !p.value() {
			if start < len(p.s) && (p.s[start] == '"' || p.s[start] == '\'') {
				return stmt, fmt.Errorf("config.toml has an unterminated string or invalid escape; leaving file untouched")
			}
			return stmt, invalid
		}
		stmt.value = p.s[start:p.i]
	}
	p.ws()
	start = p.i
	if p.comment() {
		stmt.comment = strings.TrimSpace(p.s[start:p.i])
	} else if !p.done() && !p.newline() {
		return stmt, invalid
	}
	return stmt, nil
}

func (p *tomlScan) newline() bool {
	return p.byte('\n') || p.word("\r\n")
}

func (p *tomlScan) comment() bool {
	if !p.byte('#') {
		return false
	}
	for !p.done() && !p.byte('\n') {
		p.i++
	}
	return true
}

// Only args accepts continuations. Consume whitespace and comments at
// element boundaries, never inside a string or in place of a comma.
func (p *tomlScan) stringList() ([]string, bool) {
	var items []string
	needComma := false
	for {
		p.ws()
		if p.newline() || p.comment() {
			continue
		}
		if p.byte(']') {
			return items, true
		}
		if needComma {
			if !p.byte(',') {
				return nil, false
			}
			needComma = false
			continue
		}
		start := p.i
		if p.done() || (p.s[p.i] != '"' && p.s[p.i] != '\'') || !p.stringValue() {
			return nil, false
		}
		item, ok := decodeTOMLString(p.s[start:p.i])
		if !ok {
			return nil, false
		}
		items = append(items, item)
		needComma = true
	}
}
