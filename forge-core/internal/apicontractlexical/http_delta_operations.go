package apicontractlexical

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type httpOperationDelta struct {
	Baseline  *httpDeltaOpEvidence `json:"baseline"`
	Candidate *httpDeltaOpEvidence `json:"candidate"`
	Method    string               `json:"method"`
	Path      string               `json:"path"`
	Reasons   []string             `json:"reasons"`
	Status    string               `json:"status"`
}

type httpDeltaOpEvidence struct {
	OperationID string                        `json:"operation_id"`
	Range       sourceRange                   `json:"range"`
	RequestBody *httpDeltaRequestBodyEvidence `json:"request_body"`
}

type httpDeltaRequestBodyEvidence struct {
	Range    sourceRange `json:"range"`
	Required bool        `json:"required"`
}

type httpDeltaOpKey struct{ path, method string }

type httpDeltaOpPair struct{ baseline, candidate *httpOperation }

// compareHTTPOperations compares only operation-level facts already observed
// in the admitted profile. Equal component references do not establish equal
// component bodies; the report layer must compare the entire component map.
func compareHTTPOperations(baseline, candidate []httpOperation) ([]httpOperationDelta, error) {
	union := make(map[httpDeltaOpKey]httpDeltaOpPair)
	if err := indexDeltaOperations(union, baseline, true); err != nil {
		return nil, fmt.Errorf("baseline OpenAPI operations: %w", err)
	}
	if err := indexDeltaOperations(union, candidate, false); err != nil {
		return nil, fmt.Errorf("candidate OpenAPI operations: %w", err)
	}
	keys := make([]httpDeltaOpKey, 0, len(union))
	for key := range union {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b httpDeltaOpKey) int {
		if order := cmp.Compare(a.path, b.path); order != 0 {
			return order
		}
		return cmp.Compare(a.method, b.method)
	})
	rows := make([]httpOperationDelta, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, deltaOperation(key, union[key]))
	}
	return rows, nil
}

func indexDeltaOperations(union map[httpDeltaOpKey]httpDeltaOpPair, operations []httpOperation, baseline bool) error {
	if len(operations) == 0 || len(operations) > maxHTTPOperations {
		return fmt.Errorf("operation count outside admitted profile")
	}
	ids := make(map[string]bool, len(operations))
	for i := range operations {
		op := &operations[i]
		if !validDeltaOperation(op) {
			return fmt.Errorf("invalid operation declaration at index %d", i)
		}
		key := httpDeltaOpKey{op.Path, op.Method}
		pair := union[key]
		if ids[op.OperationID] || baseline && pair.baseline != nil || !baseline && pair.candidate != nil {
			return fmt.Errorf("ambiguous operation route or ID at index %d", i)
		}
		ids[op.OperationID] = true
		if baseline {
			pair.baseline = op
		} else {
			pair.candidate = op
		}
		union[key] = pair
	}
	return nil
}

func validDeltaOperation(op *httpOperation) bool {
	method := strings.ToLower(op.Method)
	if !validHTTPPath(op.Path) || !validHTTPMethod(method) || strings.ToUpper(method) != op.Method ||
		!validHTTPIdentifier(op.OperationID) || !validDeltaRange(op.Range) ||
		len(op.Responses) == 0 || len(op.Responses) > maxHTTPResponses {
		return false
	}
	if body := op.RequestBody; body != nil {
		if method != "post" && method != "put" && method != "patch" ||
			body.Required && !body.RequiredDeclared || !deltaRangeWithin(body.Range, op.Range) ||
			!validDeltaSchema(body.Schema, body.Range) {
			return false
		}
	}
	statuses := make(map[string]bool, len(op.Responses))
	for _, response := range op.Responses {
		if !validHTTPStatus(response.Status) || statuses[response.Status] ||
			!deltaRangeWithin(response.Range, op.Range) ||
			response.Schema != nil && !validDeltaSchema(*response.Schema, response.Range) {
			return false
		}
		statuses[response.Status] = true
	}
	return true
}

func validDeltaSchema(use httpSchemaUse, span sourceRange) bool {
	return validHTTPIdentifier(use.Component) && use.Reference == httpLocalSchemaRoot+use.Component &&
		use.MediaType == httpJSONMedia && validDeltaRange(use.ComponentRange) &&
		deltaRangeWithin(use.ReferenceRange, span)
}

func validDeltaRange(span sourceRange) bool {
	return span.StartByte >= 0 && span.EndByte > span.StartByte
}

func deltaRangeWithin(inner, outer sourceRange) bool {
	return validDeltaRange(inner) && inner.StartByte >= outer.StartByte && inner.EndByte <= outer.EndByte
}

func deltaOperation(key httpDeltaOpKey, pair httpDeltaOpPair) httpOperationDelta {
	row := httpOperationDelta{
		Baseline: deltaOpEvidence(pair.baseline), Candidate: deltaOpEvidence(pair.candidate),
		Method: key.method, Path: key.path, Reasons: []string{}, Status: "unchanged",
	}
	switch {
	case pair.baseline == nil:
		row.Status, row.Reasons = "added", []string{"operation_added"}
	case pair.candidate == nil:
		row.Status, row.Reasons = "breaking", []string{"operation_removed"}
	default:
		compareRetainedOperation(&row, pair.baseline, pair.candidate)
	}
	return row
}

func deltaOpEvidence(op *httpOperation) *httpDeltaOpEvidence {
	if op == nil {
		return nil
	}
	evidence := &httpDeltaOpEvidence{OperationID: op.OperationID, Range: op.Range}
	if body := op.RequestBody; body != nil {
		evidence.RequestBody = &httpDeltaRequestBodyEvidence{Range: body.Range, Required: body.Required}
	}
	return evidence
}

func compareRetainedOperation(row *httpOperationDelta, baseline, candidate *httpOperation) {
	if baseline.OperationID != candidate.OperationID {
		row.Reasons = append(row.Reasons, "operation_id_changed")
	}
	before, after := baseline.RequestBody, candidate.RequestBody
	if (before == nil) != (after == nil) {
		row.Reasons = append(row.Reasons, "request_body_presence_changed")
	}
	if before != nil && after != nil && !equalDeltaSchema(&before.Schema, &after.Schema) {
		row.Reasons = append(row.Reasons, "request_body_schema_reference_changed")
	}
	wasRequired, nowRequired := before != nil && before.Required, after != nil && after.Required
	if wasRequired && !nowRequired {
		row.Reasons = append(row.Reasons, "request_body_requirement_relaxed")
	}
	row.Reasons = append(row.Reasons, deltaResponses(baseline.Responses, candidate.Responses)...)
	if !wasRequired && nowRequired {
		row.Status = "breaking"
		row.Reasons = append(row.Reasons, "request_body_required")
	} else if len(row.Reasons) != 0 {
		row.Status = "unknown"
	}
	slices.Sort(row.Reasons)
}

func deltaResponses(baseline, candidate []httpResponse) []string {
	byStatus := make(map[string]*httpSchemaUse, len(candidate))
	for _, response := range candidate {
		byStatus[response.Status] = response.Schema
	}
	statusChanged := len(baseline) != len(candidate)
	var presenceChanged, referenceChanged bool
	for _, before := range baseline {
		after, ok := byStatus[before.Status]
		if !ok {
			statusChanged = true
			continue
		}
		if (before.Schema == nil) != (after == nil) {
			presenceChanged = true
		} else if !equalDeltaSchema(before.Schema, after) {
			referenceChanged = true
		}
	}
	var reasons []string
	if presenceChanged {
		reasons = append(reasons, "response_body_presence_changed")
	}
	if referenceChanged {
		reasons = append(reasons, "response_schema_reference_changed")
	}
	if statusChanged {
		reasons = append(reasons, "response_status_set_changed")
	}
	return reasons
}

func equalDeltaSchema(before, after *httpSchemaUse) bool {
	if before == nil || after == nil {
		return before == after
	}
	return before.Component == after.Component && before.MediaType == after.MediaType && before.Reference == after.Reference
}
