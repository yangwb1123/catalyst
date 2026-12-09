// Package adrdecisioncontext assembles a bounded database-decision ContextPackage
// from supplied ADR head data. It does not authenticate that data, modify ADRs,
// approve changes, authenticate decision driver declarations, or instruct a model.
package adrdecisioncontext

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"forgeos/forge-core/internal/contextpackagecontract"
)

const databaseScopePrefix = "database-engine:"
const databaseOptionPrefix = "database-option:"

var databaseID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// DriverInventory is the caller's declared set of current decision-driver
// references. IDs are strictly sorted; Complete is not independent evidence.
type DriverInventory struct {
	ClaimIDs []string
	Complete bool
}

// ProposedReplacement contains already-authored exact Proposed-only v2 bytes.
type ProposedReplacement struct {
	DocumentName string
	Document     []byte
}

// Request supplies one exact v1 Context request. It must not include its own
// ADR lane source.
type Request struct {
	ContextRequest []byte
	CurrentDrivers *DriverInventory
	ProposedOption string
	ProposedADR    *ProposedReplacement
}

// Prepared is an exact preliminary Context request with no supplied ADR source.
type Prepared struct {
	base  *contextpackagecontract.BuildRequest
	input Request
}

// ScopeRef names the exact required database decision scope for the task.
func (p *Prepared) ScopeRef() string {
	if p == nil || p.base == nil {
		return ""
	}
	return databaseScopePrefix + p.base.TaskBinding.ProjectID
}

// Assemble returns a canonical v1 ContextPackage with one required untruncated
// data source. A DTO passed here does not authenticate an Accepted lifecycle
// state: the authority package is responsible for observing and supplying it.
func (p *Prepared) Assemble(head HeadObservation, tokens contextpackagecontract.TokenCounter) ([]byte, error) {
	if p == nil || p.base == nil || head.ScopeRef != p.ScopeRef() {
		return nil, fmt.Errorf("database decision head is not scoped to the context request")
	}
	if p.base.SourceBinding.AsOfUnixMS != head.ObservedAtUnixMS {
		return nil, fmt.Errorf("database decision context time must match the accepted-head observation")
	}
	if err := validateHeadData(head); err != nil {
		return nil, err
	}
	source, err := buildDecisionSource(p.input, head)
	if err != nil {
		return nil, err
	}
	request := *p.base
	request.Sources = append(slices.Clone(p.base.Sources), source)
	slices.SortFunc(request.Sources, func(a, b contextpackagecontract.Source) int {
		return strings.Compare(a.SourceID, b.SourceID)
	})
	result, err := contextpackagecontract.Assemble(&request, tokens)
	if err != nil {
		return nil, fmt.Errorf("database decision context assembly: %w", err)
	}
	return contextpackagecontract.CanonicalPackageJSON(result)
}

// Prepare validates and detaches the caller's exact Context request and
// declarations before an authority caller opens its explicit state snapshot.
func Prepare(input Request) (*Prepared, error) {
	if !databaseID.MatchString(input.ProposedOption) {
		return nil, fmt.Errorf("database decision requires one literal proposed option")
	}
	if err := validateCurrentDrivers(input.CurrentDrivers); err != nil {
		return nil, err
	}
	base, err := contextpackagecontract.DecodeCanonicalRequest(input.ContextRequest)
	if err != nil {
		return nil, fmt.Errorf("database decision context request: %w", err)
	}
	if !databaseID.MatchString(base.TaskBinding.ProjectID) {
		return nil, fmt.Errorf("database decision requires one bounded project scope")
	}
	for _, source := range base.Sources {
		if source.Category == "adr" || source.SourceID == acceptedSourceID || strings.HasPrefix(source.SourceRef, acceptedRefPrefix) {
			return nil, fmt.Errorf("database decision context contains an unverified or overlapping ADR source")
		}
	}
	input.ContextRequest = nil
	if input.CurrentDrivers != nil {
		current := *input.CurrentDrivers
		current.ClaimIDs = slices.Clone(current.ClaimIDs)
		input.CurrentDrivers = &current
	}
	if input.ProposedADR != nil {
		if err := validateReplacementBounds(input.ProposedADR); err != nil {
			return nil, err
		}
		candidate := *input.ProposedADR
		candidate.Document = slices.Clone(candidate.Document)
		input.ProposedADR = &candidate
	}
	return &Prepared{base: base, input: input}, nil
}
