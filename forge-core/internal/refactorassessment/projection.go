// Package refactorassessment binds one exact captured Go source to its
// lexical metrics and optional authored refactor plan. It does not rewrite
// files, resolve semantic ownership, run tests, or approve migration.
package refactorassessment

import (
	"bytes"
	"fmt"
	"go/token"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/sourceevidence"
)

const maxSourceBytes = 512 << 10

// Selector identifies literal same-file declarations; it is not a type- or
// dependency-resolution request.
type Selector struct {
	Constructor string `json:"constructor"`
	Receiver    string `json:"receiver"`
}

type FileInput struct {
	Path   string
	Source []byte
}

// Request selects exact preimages from one strict source capture. Byte slices
// must remain unchanged while Build or Replay is running.
type Request struct {
	ProjectProduction []byte
	GoSource          FileInput
	Selector          Selector
	Plan              *FileInput
}

type sourceSpan struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

// Build observes only the admitted lexical structure. The optional plan is
// a bounded declaration, not a finding of true responsibility or direction.
func Build(request Request) ([]byte, error) {
	if !validSourcePath(request.GoSource.Path, ".go") || strings.HasSuffix(request.GoSource.Path, "_test.go") ||
		len(request.GoSource.Source) > maxSourceBytes || !utf8.Valid(request.GoSource.Source) || !request.Selector.valid() {
		return nil, fmt.Errorf("refactor assessment requires bounded Go source and literal receiver/constructor names")
	}
	capture, err := sourceevidence.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("refactor assessment capture: %w", err)
	}
	source, err := exactSourceProof(capture, request.GoSource)
	if err != nil {
		return nil, err
	}
	metrics, err := projectMetrics(request.GoSource.Source, request.Selector)
	if err != nil {
		return nil, fmt.Errorf("refactor lexical metrics: %w", err)
	}
	plan, planSource, err := selectedPlan(capture, request, source, metrics)
	if err != nil {
		return nil, err
	}
	value := newReport(capture.Anchor(), source, request.Selector, metrics, plan, planSource)
	return sealReport(value)
}

func selectedPlan(capture *sourceevidence.Capture, request Request, source sourceProof, metrics *metricsEvidence) (*planDeclaration, *sourceProof, error) {
	if request.Plan == nil {
		return nil, nil, nil
	}
	if !validSourcePath(request.Plan.Path, ".json") || len(request.Plan.Source) > maxPlanBytes {
		return nil, nil, fmt.Errorf("selected refactor plan is outside its input profile")
	}
	proof, err := exactSourceProof(capture, *request.Plan)
	if err != nil {
		return nil, nil, err
	}
	plan, err := decodePlan(request.Plan.Source)
	if err != nil {
		return nil, nil, fmt.Errorf("authored refactor plan: %w", err)
	}
	if plan.Source.Path != source.Path || plan.Source.ContentSHA256 != source.ContentSHA256 || plan.Selector != request.Selector {
		return nil, nil, fmt.Errorf("authored plan does not name the exact selected Go preimage and selectors")
	}
	if metrics == nil {
		return nil, &proof, nil
	}
	if err := validatePlanCoverage(plan, metrics); err != nil {
		return nil, nil, fmt.Errorf("refactor plan does not cover the observed lexical inputs: %w", err)
	}
	return &plan, &proof, nil
}

// Replay reconstructs from the exact original inputs. Expected bytes cannot
// supply evidence or select a path, analysis, or review decision.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxAssessmentWire {
		return fmt.Errorf("expected refactor assessment is outside its byte bound")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("refactor assessment is not the exact reconstruction")
	}
	return nil
}

func (selector Selector) valid() bool {
	return lexicalName(selector.Receiver) && lexicalName(selector.Constructor) && selector.Receiver != selector.Constructor
}

func lexicalName(name string) bool {
	return len(name) <= 128 && name != "_" && token.IsIdentifier(name) && !strings.ContainsFunc(name, func(ch rune) bool { return ch > 127 })
}

func validSourcePath(value, suffix string) bool {
	return len(value) <= 16<<10 && strings.HasSuffix(value, suffix) && utf8.ValidString(value) &&
		!path.IsAbs(value) && path.Clean(value) == value && !strings.HasPrefix(value, "../") && !strings.ContainsAny(value, "\\\x00")
}

func safeAuthoredOrImportedText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, func(ch rune) bool {
		return unicode.IsControl(ch) || unicode.Is(unicode.Cf, ch) || unicode.Is(unicode.Zl, ch) || unicode.Is(unicode.Zp, ch)
	})
}
