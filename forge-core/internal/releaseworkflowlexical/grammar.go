package releaseworkflowlexical

import (
	"fmt"
	"strings"
)

// layout is a closed source grammar rather than a general YAML loader. It
// admits only the literal mapping/sequence keys in the checked-in deploy
// profile, simple UTF-8 prose in the known positions, and comments.
type layout struct {
	lines []sourceLine
	next  int
	err   error
}

func (p *layout) skipTrivia() {
	for p.next < len(p.lines) && p.lines[p.next].trivia() {
		p.next++
	}
}

func (p *layout) take(indent int) sourceLine {
	if p.err != nil {
		return sourceLine{}
	}
	p.skipTrivia()
	if p.next == len(p.lines) {
		p.err = fmt.Errorf("unexpected end of deploy source profile")
		return sourceLine{}
	}
	line := p.lines[p.next]
	p.next++
	if line.indent != indent {
		p.err = fmt.Errorf("deploy source line %d has unexpected shape", line.number)
	}
	return line
}

func (p *layout) literal(indent int, prefix, value string) sourceRange {
	line := p.take(indent)
	if p.err != nil {
		return sourceRange{}
	}
	want := prefix + value
	tail, found := strings.CutPrefix(line.text, want)
	if !found || (tail != "" && !strings.HasPrefix(tail, " #")) {
		p.err = fmt.Errorf("deploy source line %d differs from the closed workflow profile", line.number)
		return sourceRange{}
	}
	start := line.start + len(prefix)
	return sourceRange{StartByte: start, EndByte: start + len(value)}
}

func (p *layout) text(indent int, prefix, value string) sourceText {
	return sourceText{Range: p.literal(indent, prefix, value), Value: value}
}

func (p *layout) yes(indent int, prefix string) sourceBool {
	return sourceBool{Range: p.literal(indent, prefix, "true"), Value: true}
}

func (p *layout) title() {
	line := p.take(0)
	value, found := strings.CutPrefix(line.text, "title: ")
	if p.err == nil && (!found || !plainProse(value)) {
		p.err = fmt.Errorf("deploy source line %d requires a plain title", line.number)
	}
}

func (p *layout) description(indent int) {
	p.literal(indent, "description: ", ">")
	if p.err != nil {
		return
	}
	start := p.next
	for p.next < len(p.lines) && p.lines[p.next].indent == indent+2 &&
		!p.lines[p.next].trivia() {
		line := p.lines[p.next]
		if !plainProse(line.text) {
			p.err = fmt.Errorf("deploy source line %d requires an opaque prose line", line.number)
			return
		}
		p.next++
	}
	if p.next == start {
		p.err = fmt.Errorf("deploy source requires a folded prose body")
	}
}

func (p *layout) finish() error {
	p.skipTrivia()
	if p.err != nil {
		return p.err
	}
	if p.next != len(p.lines) {
		return fmt.Errorf("deploy source line %d is unsupported trailing content", p.lines[p.next].number)
	}
	return nil
}
