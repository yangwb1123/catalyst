package sourcealignedindex

import (
	"bytes"
	"fmt"
)

const (
	driftAPI    = "forgeos.governance.source-preimage-drift-report/v1"
	driftDomain = "forgeos.governance.source-preimage-drift-report.v1\x00"
)

type driftWire struct {
	APIVersion          string      `json:"api_version"`
	BaselineIndexSHA256 string      `json:"baseline_index_sha256"`
	Canonicalization    string      `json:"canonicalization"`
	Report              DriftReport `json:"report"`
	ReportSHA256        string      `json:"report_sha256"`
}

// BuildDriftReport seals the deterministic comparison of an opaque baseline
// and one explicitly supplied capture. It does not confer authority or time.
func BuildDriftReport(previous *ExtendedProjection, projectProduction []byte) ([]byte, error) {
	report, err := ComparePreimages(previous, projectProduction)
	if err != nil {
		return nil, err
	}
	return sealDriftReport(driftWire{
		APIVersion: driftAPI, BaselineIndexSHA256: previous.view.IndexSHA256,
		Canonicalization: "forgeos.canonical-json/v1", Report: report,
	})
}

// ReplayDriftReport never uses expected to select paths, facts, or statuses.
func ReplayDriftReport(expected []byte, previous *ExtendedProjection, projectProduction []byte) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected source drift report exceeds wire bounds")
	}
	wire, err := BuildDriftReport(previous, projectProduction)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, wire) {
		return fmt.Errorf("source drift report is not the exact comparison reassembly")
	}
	return nil
}

func sealDriftReport(value driftWire) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonicalWire(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(driftDomain, preimage)
	return encodeCanonicalWire(value)
}
