package reflectioncase

import (
	"bytes"
	"fmt"
	"slices"

	command "forgeos/forge-core/internal/commandobservationevidencecontract"
	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/governancecontract"
)

type acceptedInputs struct {
	caseValue Case
	records   map[string]*governancecontract.Record
	witnessed map[string]bool
}

// The frozen ADR-0055 UTF-8 byte profile avoids executing arbitrary caller
// callbacks in a tool-free reflection assessment.
type byteCounter struct{}

func (byteCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{
		TokenizerID:     "forgeos.token-counter.utf8-bytes/v1",
		TokenizerSHA256: "44799f99769528ecb46bcad483faf2d8ff4ab086bf32b2fe692a18f0eebea3cf",
	}
}

func (byteCounter) Count(raw []byte) (uint64, error) { return uint64(len(raw)), nil }

func validateContext(want Binding, input FirstPassInput) error {
	req, err := contextpackagecontract.DecodeCanonicalRequest(input.ContextRequestJSON)
	if err != nil {
		return fmt.Errorf("reflection ContextPackage request: %w", err)
	}
	pkg, err := contextpackagecontract.DecodeCanonicalPackage(input.ContextPackageJSON)
	if err != nil {
		return fmt.Errorf("reflection ContextPackage: %w", err)
	}
	if err := contextpackagecontract.ValidatePackage(req, pkg, byteCounter{}); err != nil {
		return fmt.Errorf("reflection ContextPackage replay: %w", err)
	}
	task, source := pkg.TaskBinding, pkg.SourceBinding
	if want.ContextSHA256 != pkg.ContextSHA256 || want.ChangeID != task.ChangeID || want.ProjectID != task.ProjectID ||
		want.RunID != task.RunID || want.TaskID != task.TaskID || want.AsOfUnixMS != source.AsOfUnixMS ||
		want.PolicySHA256 != source.PolicySHA256 || want.SourceRevision != source.SourceRevision ||
		want.SourceTreeSHA256 != source.SourceTreeSHA256 {
		return fmt.Errorf("reflection case differs from exact replayed ContextPackage scope")
	}
	return nil
}

func bindInputs(input FirstPassInput) (acceptedInputs, error) {
	var c Case
	if err := decodeExact(input.CaseJSON, &c, maxCaseBytes, CanonicalCaseJSON); err != nil {
		return acceptedInputs{}, err
	}
	for _, raw := range [][]byte{input.ContextRequestJSON, input.ContextPackageJSON, input.RecordsJSON} {
		if len(raw) == 0 || len(raw) > maxPreimageBytes {
			return acceptedInputs{}, fmt.Errorf("reflection native input violates byte bounds")
		}
	}
	if err := validateContext(c.Binding, input); err != nil {
		return acceptedInputs{}, err
	}
	records, err := bindRecords(c, input.RecordsJSON)
	if err != nil {
		return acceptedInputs{}, err
	}
	witnessed, err := bindCommandWitnesses(c, input.CommandWitnesses, records)
	if err != nil {
		return acceptedInputs{}, err
	}
	return acceptedInputs{caseValue: c, records: records, witnessed: witnessed}, nil
}

func bindRecords(c Case, raw []byte) (map[string]*governancecontract.Record, error) {
	index := make(map[string]*governancecontract.Record)
	if bytes.Equal(raw, []byte("[]")) {
		return index, nil
	}
	records, err := governancecontract.DecodeRecordSet(raw)
	if err != nil {
		return nil, fmt.Errorf("reflection native records: %w", err)
	}
	if len(records) > maxFindings {
		return nil, fmt.Errorf("reflection native record inventory exceeds its bound")
	}
	for _, record := range records {
		meta := record.Header()
		if meta.ProjectID != c.Binding.ProjectID || meta.ContextSHA256 != c.Binding.ContextSHA256 ||
			meta.PolicySHA256 != c.Binding.PolicySHA256 || meta.SourceRevision != c.Binding.SourceRevision ||
			meta.SourceTreeSHA256 != c.Binding.SourceTreeSHA256 {
			return nil, fmt.Errorf("native record %q differs from exact reflection scope", meta.RecordID)
		}
		if err := checkAssumptionInventory(c, record); err != nil {
			return nil, err
		}
		index[meta.RecordID] = record
	}
	return index, nil
}

func checkAssumptionInventory(c Case, record *governancecontract.Record) error {
	if record.Claim == nil || record.Claim.Spec.ClaimType != "assumption" {
		return nil
	}
	claim := record.Claim
	if claim.Metadata.CreatedBy.RunID != c.Binding.RunID || claim.Metadata.Scope != c.Binding.TaskID {
		return fmt.Errorf("native assumption does not match declared task and run")
	}
	if !slices.ContainsFunc(c.Assumptions, func(a AssumptionRequirement) bool { return a.RecordID == claim.Metadata.RecordID }) {
		return fmt.Errorf("supplied assumption was omitted from case inventory")
	}
	return nil
}

func bindCommandWitnesses(c Case, items []CommandWitness, records map[string]*governancecontract.Record) (map[string]bool, error) {
	if len(items) > maxSelection {
		return nil, fmt.Errorf("command witness inventory exceeds its bound")
	}
	remaining := maxPreimageBytes
	bound := make(map[string]bool, len(items))
	for i, item := range items {
		if !identifier(item.EvidenceID) || i > 0 && items[i-1].EvidenceID >= item.EvidenceID ||
			len(item.RequestJSON) == 0 || len(item.RequestJSON) > remaining {
			return nil, fmt.Errorf("command witnesses must be bounded and uniquely ordered")
		}
		remaining -= len(item.RequestJSON)
		inScope := slices.ContainsFunc(c.RequiredVerifications, func(v VerificationRequirement) bool {
			return v.EvidenceID != nil && *v.EvidenceID == item.EvidenceID
		})
		record := records[item.EvidenceID]
		if !inScope || record == nil || record.Evidence == nil {
			return nil, fmt.Errorf("command witness has no exact selected EvidenceRecord")
		}
		if err := command.CompareEvidence(item.RequestJSON, record.RecordJSON()); err != nil {
			return nil, fmt.Errorf("re-adapt reflection command witness: %w", err)
		}
		bound[item.EvidenceID] = true
	}
	return bound, nil
}
