//go:build unix

package sourcealignedindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestDriftReportWireRetainsExactBindingsAndRejectsForgedImpact(t *testing.T) {
	corpus, baseline := buildDriftBaseline(t)
	writeAlignedSource(t, corpus.root, alignedModule+"/visible_inventory_change.go", []byte("package main\n"))
	comparison := captureDriftSnapshot(t, corpus, alignedProject, "fresh-declared-label")
	exact, err := BuildDriftReport(baseline, comparison)
	if err != nil || ReplayDriftReport(exact, baseline, comparison) != nil {
		t.Fatalf("exact deterministic source drift report did not replay: %v", err)
	}
	decoded := verifyDriftWireSeal(t, exact)
	if decoded.BaselineIndexSHA256 != baseline.view.IndexSHA256 ||
		decoded.Report.BaselineSourceEnvelopeSHA256 != baseline.view.SourceEnvelopeSHA256 ||
		decoded.Report.ComparisonSourceEnvelopeSHA256 != fixtureSpine(t, comparison).EnvelopeSHA256 ||
		!decoded.Report.GoSelectionRequiresInvestigation || decoded.Report.ImpactStatus != "unknown" {
		t.Fatal("report lost immutable input bindings or concealed an investigation trigger")
	}
	decoded.Report.ImpactStatus = "none"
	pretended, err := sealDriftReport(decoded)
	if err != nil {
		t.Fatal(err)
	}
	verifyDriftWireSeal(t, pretended)
	if ReplayDriftReport(pretended, baseline, comparison) == nil ||
		ReplayDriftReport(exact, baseline, corpus.request.ProjectProduction) == nil ||
		ReplayDriftReport(append(bytes.Clone(exact), '\n'), baseline, comparison) == nil {
		t.Fatal("replayed drift accepted a forged no-impact claim, source replacement, or modified representation")
	}
}

func verifyDriftWireSeal(t *testing.T, raw []byte) driftWire {
	t.Helper()
	var out driftWire
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.APIVersion != "forgeos.governance.source-preimage-drift-report/v1" ||
		out.Canonicalization != "forgeos.canonical-json/v1" || len(out.ReportSHA256) != 64 {
		t.Fatal("unexpected source-preimage drift report framing")
	}
	needle := []byte(`"report_sha256":"` + out.ReportSHA256 + `"`)
	blanked := bytes.Replace(raw, needle, []byte(`"report_sha256":""`), 1)
	digest := sha256.Sum256(append([]byte("forgeos.governance.source-preimage-drift-report.v1\x00"), blanked...))
	if out.ReportSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatal("drift report digest is not source replay domain bound")
	}
	return out
}
