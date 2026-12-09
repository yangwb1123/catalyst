package apicontractlexical

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	deltaNoContent            = `"204":{"description":"empty"}`
	deltaOptionalBody         = `"requestBody":{"content":` + deltaJSONOne + `},`
	deltaExplicitOptionalBody = `"requestBody":{"required":false,"content":` + deltaJSONOne + `},`
	deltaRequiredBody         = `"requestBody":{"required":true,"content":` + deltaJSONOne + `},`
	deltaJSONOne              = `{"application/json":{"schema":{"$ref":"#/components/schemas/One"}}}`
	deltaJSONTwo              = `{"application/json":{"schema":{"$ref":"#/components/schemas/Two"}}}`
)

func TestHTTPOperationDeltaUsesWireKeysAndSortsUnion(t *testing.T) {
	before := deltaTestOperations(t, `"/z":{"get":`+deltaJSONOperation("retired", "", deltaNoContent)+
		`},"/a":{"get":`+deltaJSONOperation("read", "", deltaNoContent)+
		`,"post":`+deltaJSONOperation("write", deltaOptionalBody, deltaNoContent)+`}`)
	after := deltaTestOperations(t, `"/b":{"get":`+deltaJSONOperation("added", "", deltaNoContent)+
		`},"/a":{"post":`+deltaJSONOperation("write", deltaRequiredBody, deltaNoContent)+
		`,"get":`+deltaJSONOperation("read", "", deltaNoContent)+`}`)
	rows, err := compareHTTPOperations(before, after)
	if err != nil || len(rows) != 4 {
		t.Fatalf("changes = %+v, err = %v", rows, err)
	}
	assertDeltaOperation(t, rows[0], "/a", "GET", "unchanged")
	assertDeltaOperation(t, rows[1], "/a", "POST", "breaking", "request_body_required")
	assertDeltaOperation(t, rows[2], "/b", "GET", "added", "operation_added")
	assertDeltaOperation(t, rows[3], "/z", "GET", "breaking", "operation_removed")
	if rows[2].Baseline != nil || rows[2].Candidate.OperationID != "added" ||
		rows[3].Candidate != nil || rows[3].Baseline.OperationID != "retired" {
		t.Fatalf("unmatched operation evidence missing or fabricated: %+v", rows)
	}
	if body := rows[1].Candidate.RequestBody; !body.Required || body.Range != after[1].RequestBody.Range ||
		rows[1].Baseline.RequestBody.Required || rows[1].Baseline.Range != before[1].Range {
		t.Fatalf("requiredness row lost source evidence: %+v", rows[1])
	}
	slices.Reverse(before)
	slices.Reverse(after)
	permuted, err := compareHTTPOperations(before, after)
	if err != nil || !reflect.DeepEqual(rows, permuted) {
		t.Fatalf("caller operation order changed output: %+v %v", permuted, err)
	}
}

func TestHTTPOperationDeltaRetainsMixedReasons(t *testing.T) {
	before := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("write", deltaOptionalBody,
		`"200":{"description":"JSON","content":`+deltaJSONOne+`},`+deltaNoContent+`,"400":{"description":"error"}`)+`}`)
	after := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("writeRenamed",
		strings.Replace(deltaRequiredBody, deltaJSONOne, deltaJSONTwo, 1),
		`"200":{"description":"JSON","content":`+deltaJSONTwo+`},"204":{"description":"body","content":`+deltaJSONOne+`},"404":{"description":"error"}`)+`}`)
	slices.Reverse(after[0].Responses)
	rows, err := compareHTTPOperations(before, after)
	if err != nil || len(rows) != 1 {
		t.Fatalf("changes = %+v, err = %v", rows, err)
	}
	assertDeltaOperation(t, rows[0], "/tasks", "POST", "breaking", "operation_id_changed",
		"request_body_required", "request_body_schema_reference_changed", "response_body_presence_changed",
		"response_schema_reference_changed", "response_status_set_changed")
	rows, err = compareHTTPOperations(after, before)
	if err != nil || len(rows) != 1 {
		t.Fatalf("reverse changes = %+v, err = %v", rows, err)
	}
	assertDeltaOperation(t, rows[0], "/tasks", "POST", "unknown", "operation_id_changed",
		"request_body_requirement_relaxed", "request_body_schema_reference_changed", "response_body_presence_changed",
		"response_schema_reference_changed", "response_status_set_changed")
}

func TestHTTPOperationDeltaNormalizesDefaultButDistinguishesBodyPresence(t *testing.T) {
	for _, tc := range []struct {
		before, after, status string
		reasons               []string
	}{
		{deltaOptionalBody, deltaExplicitOptionalBody, "unchanged", nil},
		{"", deltaOptionalBody, "unknown", []string{"request_body_presence_changed"}},
		{"", deltaRequiredBody, "breaking", []string{"request_body_presence_changed", "request_body_required"}},
		{deltaRequiredBody, "", "unknown", []string{"request_body_presence_changed", "request_body_requirement_relaxed"}},
	} {
		before := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("write", tc.before, deltaNoContent)+`}`)
		after := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("write", tc.after, deltaNoContent)+`}`)
		rows, err := compareHTTPOperations(before, after)
		if err != nil || len(rows) != 1 {
			t.Fatalf("changes = %+v, err = %v", rows, err)
		}
		assertDeltaOperation(t, rows[0], "/tasks", "POST", tc.status, tc.reasons...)
		if tc.before == "" && rows[0].Baseline.RequestBody != nil || tc.after == "" && rows[0].Candidate.RequestBody != nil {
			t.Fatalf("absent request unexpectedly has evidence: %+v", rows[0])
		}
	}
}

func TestHTTPOperationDeltaRejectsAmbiguousAndInvalidNativeShape(t *testing.T) {
	input := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("write", deltaRequiredBody, deltaNoContent)+`}`)
	other := input[0]
	other.Path = "/other"
	for _, ambiguous := range [][]httpOperation{
		{}, make([]httpOperation, maxHTTPOperations+1), {input[0], input[0]}, {input[0], other},
	} {
		assertDeltaRejectsSide(t, input, ambiguous)
	}
	for _, change := range []func(*httpOperation){
		func(op *httpOperation) { op.Method = "post" },
		func(op *httpOperation) { op.Path = "/tasks/{id}" },
		func(op *httpOperation) { op.OperationID = "contains whitespace" },
		func(op *httpOperation) { op.Range.StartByte = -1 },
		func(op *httpOperation) { op.Responses = append(op.Responses, op.Responses[0]) },
		func(op *httpOperation) { op.Responses[0].Status = "2XX" },
		func(op *httpOperation) { op.RequestBody.RequiredDeclared = false },
		func(op *httpOperation) { op.RequestBody.Schema.ReferenceRange.StartByte = 0 },
	} {
		rejected := deltaTestOperations(t, `"/tasks":{"post":`+deltaJSONOperation("write", deltaRequiredBody, deltaNoContent)+`}`)
		change(&rejected[0])
		assertDeltaRejectsSide(t, input, rejected)
	}
}

func assertDeltaRejectsSide(t *testing.T, valid, invalid []httpOperation) {
	t.Helper()
	if rows, err := compareHTTPOperations(invalid, valid); err == nil || rows != nil {
		t.Fatalf("accepted invalid baseline: %+v", rows)
	}
	if rows, err := compareHTTPOperations(valid, invalid); err == nil || rows != nil {
		t.Fatalf("accepted invalid candidate: %+v", rows)
	}
}

func assertDeltaOperation(t *testing.T, row httpOperationDelta, path, method, status string, reasons ...string) {
	t.Helper()
	if row.Path != path || row.Method != method || row.Status != status || row.Reasons == nil ||
		!slices.Equal(row.Reasons, reasons) {
		t.Fatalf("row %s %s = %+v; want %s with %v", method, path, row, status, reasons)
	}
}

func deltaTestOperations(t *testing.T, paths string) []httpOperation {
	t.Helper()
	const header = `{"openapi":"3.1.0","info":{"title":"Synthetic","version":"1"},"paths":{`
	const tail = `},"components":{"schemas":{"One":{"type":"object"},"Two":true}}}`
	contract, err := extractHTTPSource(header + paths + tail)
	if err != nil {
		t.Fatal(err)
	}
	return contract.Operations
}

func deltaJSONOperation(id, body, responses string) string {
	return `{"operationId":"` + id + `",` + body + `"responses":{` + responses + `}}`
}
