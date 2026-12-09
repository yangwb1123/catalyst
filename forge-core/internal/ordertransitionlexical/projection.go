// Package ordertransitionlexical projects one closed Go status predicate and
// its local declarations from exact, caller-selected source. It does not
// type-check a build or establish an aggregate's runtime behavior.
package ordertransitionlexical

import (
	"bytes"
	"fmt"
	"go/token"
	"path"
	"strings"
	"unicode/utf8"

	"forgeos/forge-core/internal/sourceevidence"
)

const maxOrderRuleSource = 256 << 10

// Selector names an exact aggregate, field, state type and function in one file.
type Selector struct {
	AggregateType string `json:"aggregate_type"`
	Function      string `json:"function"`
	StateField    string `json:"state_field"`
	StatusType    string `json:"status_type"`
}

// Request carries one exact capture and the selected original Go file bytes.
// Callers must not mutate the byte slices during Build or Replay.
type Request struct {
	ProjectProduction []byte
	SourcePath        string
	Source            []byte
	Selector          Selector
}

// Build emits only a source-bound lexical rule. Unsupported selected Go
// constructs yield unknown, not proof of a terminal state or absent transition.
func Build(request Request) ([]byte, error) {
	if !validRuleSourcePath(request.SourcePath) || len(request.Source) == 0 ||
		len(request.Source) > maxOrderRuleSource || !utf8.Valid(request.Source) || !request.Selector.valid() {
		return nil, fmt.Errorf("order transition requires bounded source and exact literal Go selectors")
	}
	capture, err := sourceevidence.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("order transition capture: %w", err)
	}
	file, ok := capture.Witness(request.SourcePath)
	if !ok || file.Bytes != int64(len(request.Source)) || file.ContentSHA256 != rawDigest(request.Source) {
		return nil, fmt.Errorf("selected order transition Go source has no matching regular capture evidence")
	}
	rule, err := parseTransitionRule(request.Source, request.Selector)
	if err != nil {
		return nil, fmt.Errorf("order transition Go syntax: %w", err)
	}
	return sealReport(newReport(capture.Anchor(), file, request.Selector, rule))
}

// Replay independently reconstructs the exact original-source projection.
// Expected bytes never supply a selector, transition, or evidence of execution.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxOrderRuleWire {
		return fmt.Errorf("expected order transition report is outside bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("order transition report is not exact source replay")
	}
	return nil
}

func (s Selector) valid() bool {
	for _, name := range []string{s.AggregateType, s.Function, s.StateField, s.StatusType} {
		if len(name) > 128 || name == "_" || !token.IsIdentifier(name) || strings.ContainsFunc(name, func(ch rune) bool { return ch > 127 }) {
			return false
		}
	}
	return s.AggregateType != s.StatusType && s.Function != s.AggregateType && s.Function != s.StatusType
}

func validRuleSourcePath(name string) bool {
	return len(name) <= 16<<10 && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") &&
		!path.IsAbs(name) && path.Clean(name) == name && !strings.HasPrefix(name, "../") &&
		!strings.ContainsAny(name, "\\\x00") && utf8.ValidString(name)
}
