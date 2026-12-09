package authorizedtransactionspeccontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"forgeos/forge-core/internal/approvalrecordcontract"
	"forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

// ProjectionInputs are exact upstream declarations needed by the unsigned projection.
type ProjectionInputs struct {
	Transaction     *kd.DecisionTransaction
	CapabilityGrant []byte
	ApprovalRecords [][]byte
}

// DeclaredInputs add the requested action needed by the outer relation closure.
type DeclaredInputs struct {
	Transaction     *kd.DecisionTransaction
	CapabilityGrant []byte
	RequestedAction []byte
	ApprovalRecords [][]byte
}

type validatedInputs struct {
	transaction *kd.DecisionTransaction
	grant       map[string]any
	action      map[string]any
	records     []map[string]any
	grantRaw    json.RawMessage
	actionRaw   json.RawMessage
	recordRaws  []json.RawMessage
}

func validateInputs(input DeclaredInputs) (*validatedInputs, error) {
	base, err := validateProjectionInputs(ProjectionInputs{Transaction: input.Transaction,
		CapabilityGrant: input.CapabilityGrant, ApprovalRecords: input.ApprovalRecords})
	if err != nil {
		return nil, err
	}
	action, err := decodeRequestedAction(input.RequestedAction)
	if err != nil {
		return nil, fmt.Errorf("RequestedAction: %w", err)
	}
	base.action, base.actionRaw = action, cloneRaw(input.RequestedAction)
	return base, nil
}

func validateProjectionInputs(input ProjectionInputs) (*validatedInputs, error) {
	if input.Transaction == nil {
		return nil, fmt.Errorf("DecisionTransaction is required")
	}
	transaction, err := cloneTransaction(input.Transaction)
	if err != nil {
		return nil, err
	}
	grant, err := capabilitygrantcontract.DecodeCanonicalGrant(input.CapabilityGrant)
	if err != nil {
		return nil, fmt.Errorf("CapabilityGrant: %w", err)
	}
	if input.ApprovalRecords == nil || len(input.ApprovalRecords) > maxApprovals {
		return nil, fmt.Errorf("ApprovalRecord count must be 0..%d", maxApprovals)
	}
	records, raws, err := decodeApprovalRecords(input.ApprovalRecords)
	if err != nil {
		return nil, err
	}
	return &validatedInputs{transaction: transaction, grant: grant, records: records,
		grantRaw: cloneRaw(input.CapabilityGrant), recordRaws: raws}, nil
}

func cloneTransaction(value *kd.DecisionTransaction) (*kd.DecisionTransaction, error) {
	if err := kd.ValidateDecisionTransaction(value); err != nil {
		return nil, fmt.Errorf("DecisionTransaction: %w", err)
	}
	raw, err := kd.CanonicalJSON(value)
	if err != nil {
		return nil, err
	}
	return kd.DecodeDecisionTransaction(raw)
}

func decodeApprovalRecords(raws [][]byte) ([]map[string]any, []json.RawMessage, error) {
	records := make([]map[string]any, len(raws))
	clones := make([]json.RawMessage, len(raws))
	for index, raw := range raws {
		record, err := approvalrecordcontract.DecodeCanonicalRecord(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("ApprovalRecord[%d]: %w", index, err)
		}
		records[index], clones[index] = record, cloneRaw(raw)
	}
	return records, clones, nil
}

func decodeRequestedAction(raw []byte) (map[string]any, error) {
	canonical, err := canonicalizeEncodedJSON(raw, maxRequestedActionBytes)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("requested action must be exact canonical JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	value, err = normalizeNumbers(value)
	if err != nil {
		return nil, err
	}
	action, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("requested action root must be an object")
	}
	encoded, err := capabilitygrantcontract.CanonicalRequestedActionJSON(action)
	if err != nil {
		return nil, fmt.Errorf("requested action is invalid: %w", err)
	}
	if !bytes.Equal(encoded, raw) {
		return nil, fmt.Errorf("requested action is not exact ADR-0056 canonical JSON")
	}
	return action, nil
}

func normalizeNumbers(value any) (any, error) {
	switch node := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(node.String(), 10, 64)
		if err != nil || strconv.FormatInt(parsed, 10) != node.String() {
			return nil, fmt.Errorf("number %q is not a canonical signed int64", node)
		}
		return parsed, nil
	case []any:
		for index, item := range node {
			parsed, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			node[index] = parsed
		}
	case map[string]any:
		for key, item := range node {
			parsed, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			node[key] = parsed
		}
	}
	return value, nil
}

func cloneRaw(raw []byte) json.RawMessage {
	return append(json.RawMessage(nil), raw...)
}

func inputsFromClosure(value *ProjectionClosure) DeclaredInputs {
	records := make([][]byte, len(value.ApprovalRecords))
	for index, raw := range value.ApprovalRecords {
		records[index] = append([]byte(nil), raw...)
	}
	return DeclaredInputs{Transaction: &value.Transaction,
		CapabilityGrant: append([]byte(nil), value.CapabilityGrant...),
		RequestedAction: append([]byte(nil), value.RequestedAction...),
		ApprovalRecords: records}
}

func projectionInputsFromClosure(value *ProjectionClosure) ProjectionInputs {
	input := inputsFromClosure(value)
	return ProjectionInputs{Transaction: input.Transaction,
		CapabilityGrant: input.CapabilityGrant, ApprovalRecords: input.ApprovalRecords}
}
