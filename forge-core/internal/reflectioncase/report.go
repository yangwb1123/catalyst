package reflectioncase

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

type report struct {
	APIVersion         string           `json:"api_version"`
	Authorization      string           `json:"authorization"`
	Canonicalization   string           `json:"canonicalization"`
	FirstPass          firstPass        `json:"first_pass"`
	LifecycleEffect    string           `json:"lifecycle_effect"`
	RationaleSHA256    *string          `json:"rationale_sha256"`
	RationaleTreatment string           `json:"rationale_treatment"`
	ReportSHA256       string           `json:"report_sha256"`
	RouteClosure       string           `json:"route_closure"`
	RoutingReceipts    []routingReceipt `json:"routing_receipts"`
}

// BuildReport compares the first-pass bytes with a complete reconstruction
// before admitting the second pass. Rationale remains a detached digest; it
// never determines a finding, receipt, gate verdict, or learning state.
func BuildReport(input FirstPassInput, lockedJSON, routeJSON, rationale []byte) ([]byte, error) {
	if len(lockedJSON) == 0 || len(lockedJSON) > maxResultBytes || len(rationale) > maxRationaleBytes || !utf8.Valid(rationale) {
		return nil, fmt.Errorf("reflection lock or rationale violates its byte boundary")
	}
	lock, err := deriveFirstPass(input)
	if err != nil {
		return nil, err
	}
	exact, err := encode(lock, maxResultBytes)
	if err != nil || !bytes.Equal(exact, lockedJSON) {
		return nil, fmt.Errorf("first pass does not match exact evidence-first reconstruction")
	}
	receipts, err := prepareRouting(lock, routeJSON)
	if err != nil {
		return nil, err
	}
	out := report{APIVersion: ReportAPI, Authorization: "none", Canonicalization: Canonicalization, FirstPass: lock,
		LifecycleEffect: "none", RationaleTreatment: "absent", RouteClosure: "declared_proposal_descriptors_only",
		RoutingReceipts: receipts}
	if len(rationale) != 0 {
		rationaleDigest := rawDigest(rationale)
		out.RationaleSHA256, out.RationaleTreatment = &rationaleDigest, "unverified_non_evidentiary"
	}
	raw, err := encode(out, maxResultBytes-64)
	if err != nil {
		return nil, err
	}
	out.ReportSHA256 = sealedDigest(domainReport, raw)
	return encode(out, maxResultBytes)
}

// Replay exactly rebuilds both passes from their independent preimages.
func Replay(expected []byte, input FirstPassInput, lockedJSON, routeJSON, rationale []byte) error {
	if len(expected) == 0 || len(expected) > maxResultBytes {
		return fmt.Errorf("expected reflection report violates byte bounds")
	}
	actual, err := BuildReport(input, lockedJSON, routeJSON, rationale)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("reflection report does not match exact reconstruction")
	}
	return nil
}
