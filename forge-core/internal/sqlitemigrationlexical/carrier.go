package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	carrierMaxItems     = 64
	carrierMaxNameBytes = 160
	carrierMaxComment   = 64
)

type carrierScanner struct {
	raw []byte
	pos int
}

// selectLiteral admits only a Rust carrier consisting of ordinary top-level
// string consts with no attributes, escapes, or generated expressions. The
// selected span is the original UTF-8 content, excluding its quotes.
func selectLiteral(raw []byte, constant string) (span, error) {
	if !validCarrierSource(raw) || !validCarrierName(constant) {
		return span{}, fmt.Errorf("Rust carrier source or selector is outside lexical bounds")
	}
	s := carrierScanner{raw: raw}
	seen := make(map[string]bool)
	var selected span
	for {
		if err := s.skipTrivia(); err != nil {
			return span{}, err
		}
		if s.pos == len(raw) {
			break
		}
		if len(seen) == carrierMaxItems {
			return span{}, fmt.Errorf("Rust carrier item limit exceeded")
		}
		name, value, err := s.constItem()
		if err != nil {
			return span{}, err
		}
		if seen[name] {
			return span{}, fmt.Errorf("duplicate Rust carrier constant")
		}
		seen[name] = true
		if name == constant {
			selected = value
		}
	}
	if !seen[constant] || selected.start == selected.end {
		return span{}, fmt.Errorf("selected Rust literal is absent or empty")
	}
	return selected, nil
}

func validCarrierSource(raw []byte) bool {
	if len(raw) == 0 || len(raw) > maxSourceBytes || !utf8.Valid(raw) {
		return false
	}
	for _, b := range raw {
		if b < 0x20 && b != '\n' && b != '\t' || b == 0x7f {
			return false
		}
	}
	return true
}

func validCarrierName(name string) bool {
	if len(name) == 0 || len(name) > carrierMaxNameBytes || !carrierNameStart(name[0]) {
		return false
	}
	for i := 1; i < len(name); i++ {
		if !carrierNamePart(name[i]) {
			return false
		}
	}
	const excluded = " _ Self abstract as async await become box break const continue crate do dyn else enum extern false fn for gen if impl in let loop macro match mod move mut override priv pub ref return safe self static struct super trait true try type typeof union unsafe unsized use virtual where while yield "
	return !strings.Contains(excluded, " "+name+" ")
}

func carrierNameStart(b byte) bool {
	return b == '_' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

func carrierNamePart(b byte) bool {
	return carrierNameStart(b) || b >= '0' && b <= '9'
}

func (s *carrierScanner) constItem() (string, span, error) {
	start, err := s.token()
	if err != nil {
		return "", span{}, err
	}
	if start == "pub" {
		err = s.require("(", "super", ")", "const")
	} else if start != "const" {
		err = fmt.Errorf("unsupported Rust carrier item")
	}
	if err != nil {
		return "", span{}, err
	}
	name, err := s.token()
	if err != nil {
		return "", span{}, err
	}
	if !validCarrierName(name) {
		return "", span{}, fmt.Errorf("invalid Rust carrier constant name")
	}
	if err := s.require(":", "&", "str", "=", "\""); err != nil {
		return "", span{}, err
	}
	value, err := s.literalContent()
	if err != nil {
		return "", span{}, err
	}
	if err := s.require(";"); err != nil {
		return "", span{}, err
	}
	return name, value, nil
}

func (s *carrierScanner) require(tokens ...string) error {
	for _, expected := range tokens {
		actual, err := s.token()
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("unsupported Rust carrier declaration shape: expected %q", expected)
		}
	}
	return nil
}

func (s *carrierScanner) token() (string, error) {
	if err := s.skipTrivia(); err != nil {
		return "", err
	}
	if s.pos == len(s.raw) {
		return "", fmt.Errorf("unexpected end of Rust carrier")
	}
	start := s.pos
	s.pos++
	if carrierNameStart(s.raw[start]) {
		for s.pos < len(s.raw) && carrierNamePart(s.raw[s.pos]) {
			s.pos++
		}
	}
	return string(s.raw[start:s.pos]), nil
}

func (s *carrierScanner) literalContent() (span, error) {
	start := s.pos
	for s.pos < len(s.raw) {
		b := s.raw[s.pos]
		s.pos++
		switch b {
		case '"':
			return span{start: start, end: s.pos - 1}, nil
		case '\\':
			return span{}, fmt.Errorf("Rust carrier literals cannot contain escapes")
		}
	}
	return span{}, fmt.Errorf("unterminated Rust carrier literal")
}

func (s *carrierScanner) skipTrivia() error {
	for s.pos < len(s.raw) {
		tail := s.raw[s.pos:]
		switch {
		case tail[0] == ' ' || tail[0] == '\t' || tail[0] == '\n':
			s.pos++
		case carrierDocComment(tail):
			return fmt.Errorf("Rust carrier attributes and documentation comments are unsupported")
		case bytes.HasPrefix(tail, []byte("//")):
			end := bytes.IndexByte(tail, '\n')
			if end < 0 {
				s.pos = len(s.raw)
			} else {
				s.pos += end + 1
			}
		case bytes.HasPrefix(tail, []byte("/*")):
			if err := s.blockComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func carrierDocComment(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte("///")) || bytes.HasPrefix(raw, []byte("//!")) ||
		bytes.HasPrefix(raw, []byte("/**")) || bytes.HasPrefix(raw, []byte("/*!"))
}

func (s *carrierScanner) blockComment() error {
	s.pos += 2
	for depth := 1; s.pos+1 < len(s.raw); {
		switch pair := s.raw[s.pos : s.pos+2]; {
		case pair[0] == '*' && pair[1] == '/':
			depth--
			s.pos += 2
			if depth == 0 {
				return nil
			}
		case pair[0] == '/' && pair[1] == '*':
			depth++
			if depth > carrierMaxComment {
				return fmt.Errorf("Rust carrier comment nesting limit exceeded")
			}
			s.pos += 2
		default:
			s.pos++
		}
	}
	return fmt.Errorf("unterminated Rust carrier block comment")
}
