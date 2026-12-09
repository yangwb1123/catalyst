package grantrequestsetcontract

import (
	"fmt"
	"sort"
)

type relationState struct {
	entryByHash   map[string]*Entry
	actionByHash  map[string]map[string]any
	roleByHash    map[string]GrantRelation
	verifiers     map[string]int
	compensations map[string]int
}

func validateMatrix(set *GrantRequestSet, actions []map[string]any) error {
	if len(set.GrantRelationMatrix) != len(set.Entries) {
		return fmt.Errorf("grant_relation_matrix must contain exactly one row per entry")
	}
	state := newRelationState(set, actions)
	prior := ""
	for index, row := range set.GrantRelationMatrix {
		key := row.PrimaryRequestSHA256 + "\x00" + row.RequestRole + "\x00" + row.RequestSHA256
		if index > 0 && key <= prior {
			return fmt.Errorf("grant_relation_matrix must be strictly tuple-sorted")
		}
		prior = key
		if err := state.add(row); err != nil {
			return err
		}
	}
	if len(state.roleByHash) != len(set.Entries) {
		return fmt.Errorf("every entry must have exactly one grant relation role")
	}
	return state.validateGroups()
}

func newRelationState(set *GrantRequestSet, actions []map[string]any) *relationState {
	state := &relationState{entryByHash: map[string]*Entry{}, actionByHash: map[string]map[string]any{},
		roleByHash: map[string]GrantRelation{}, verifiers: map[string]int{}, compensations: map[string]int{}}
	for index := range set.Entries {
		digest := set.Entries[index].ProposalBoundGrantRequest.RequestSHA256
		state.entryByHash[digest], state.actionByHash[digest] = &set.Entries[index], actions[index]
	}
	return state
}

func (state *relationState) add(row GrantRelation) error {
	if err := validateHash(row.PrimaryRequestSHA256, "primary_request_sha256"); err != nil {
		return err
	}
	if err := validateHash(row.RequestSHA256, "request_sha256"); err != nil {
		return err
	}
	if _, exists := state.entryByHash[row.RequestSHA256]; !exists {
		return fmt.Errorf("grant relation references an unknown request")
	}
	if _, exists := state.roleByHash[row.RequestSHA256]; exists {
		return fmt.Errorf("request has duplicate grant relation roles")
	}
	if row.RequestRole != "primary" && row.RequestRole != "verifier" && row.RequestRole != "compensation" {
		return fmt.Errorf("request_role is outside the closed vocabulary")
	}
	if row.RequestRole == "primary" && row.PrimaryRequestSHA256 != row.RequestSHA256 {
		return fmt.Errorf("primary relation must self-reference")
	}
	state.roleByHash[row.RequestSHA256] = row
	if row.RequestRole == "verifier" {
		state.verifiers[row.PrimaryRequestSHA256]++
	}
	if row.RequestRole == "compensation" {
		state.compensations[row.PrimaryRequestSHA256]++
	}
	return nil
}

func (state *relationState) validateGroups() error {
	primaryHashes := make([]string, 0)
	for request, row := range state.roleByHash {
		if row.RequestRole == "primary" {
			primaryHashes = append(primaryHashes, request)
		}
	}
	sort.Strings(primaryHashes)
	for request, row := range state.roleByHash {
		if row.RequestRole != "primary" {
			primary, exists := state.roleByHash[row.PrimaryRequestSHA256]
			if !exists || primary.RequestRole != "primary" {
				return fmt.Errorf("support relation has no primary")
			}
			if err := state.validateSupport(row); err != nil {
				return err
			}
		}
		if _, exists := state.entryByHash[request]; !exists {
			return fmt.Errorf("relation entry is absent")
		}
	}
	for _, digest := range primaryHashes {
		if err := state.validateCardinality(digest); err != nil {
			return err
		}
	}
	return nil
}

func (state *relationState) validateCardinality(primary string) error {
	if state.verifiers[primary] != 1 {
		return fmt.Errorf("each primary requires exactly one verifier")
	}
	entry := state.entryByHash[primary]
	required := entry.Transaction.Compensation.Applicability == "required"
	if (state.compensations[primary] == 1) != required || state.compensations[primary] > 1 {
		return fmt.Errorf("compensation relation differs from primary applicability")
	}
	return nil
}

func (state *relationState) validateSupport(row GrantRelation) error {
	primary := state.entryByHash[row.PrimaryRequestSHA256]
	support := state.entryByHash[row.RequestSHA256]
	action := state.actionByHash[row.RequestSHA256]
	if support.Transaction.Compensation.Applicability != "not_applicable" {
		return fmt.Errorf("support requests cannot recursively require compensation")
	}
	if row.RequestRole == "verifier" {
		return validateVerifier(primary, support, action)
	}
	return validateCompensation(primary, support)
}

func validateVerifier(primary, support *Entry, action map[string]any) error {
	declared := primary.Transaction.Verifier
	request := support.ProposalBoundGrantRequest
	timeout, ok := actionTimeout(action)
	if request.Capability != declared.Capability || request.Subject != declared.Principal {
		return fmt.Errorf("verifier request differs from primary verifier declaration")
	}
	if !ok || timeout > declared.TimeoutMS || request.Budget.TimeoutMS > declared.TimeoutMS ||
		support.Transaction.Budget.TimeoutMS > declared.TimeoutMS {
		return fmt.Errorf("verifier timeout exceeds primary verifier declaration")
	}
	return nil
}

func validateCompensation(primary, support *Entry) error {
	declared := primary.Transaction.Compensation
	request := support.ProposalBoundGrantRequest
	if declared.Applicability != "required" || declared.Capability == nil || declared.RequestedActionSHA256 == nil {
		return fmt.Errorf("compensation support lacks a required primary declaration")
	}
	if request.Capability != *declared.Capability || request.RequestedActionSHA256 != *declared.RequestedActionSHA256 {
		return fmt.Errorf("compensation request differs from primary declaration")
	}
	return nil
}
