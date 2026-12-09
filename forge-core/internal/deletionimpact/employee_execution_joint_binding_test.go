package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	commandcontract "forgeos/forge-core/internal/commandobservationevidencecontract"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	employeeAssessmentExecutionAPI    = "forgeos.test.shared-capture-employee-assessment-execution/v1"
	employeeAssessmentExecutionDomain = "forgeos.test.shared-capture-employee-assessment-execution.v1\x00"
	employeeAssessmentExecutionMax    = maxAssessmentWireBytes + 2*maxWireBytes
)

type employeeAssessmentExecutionBinding struct {
	APIVersion           string          `json:"api_version"`
	Assessment           json.RawMessage `json:"assessment"`
	AssessmentSHA256     string          `json:"assessment_sha256"`
	Atomic               bool            `json:"atomic"`
	Authorization        string          `json:"authorization"`
	Canonicalization     string          `json:"canonicalization"`
	Execution            json.RawMessage `json:"execution"`
	ExecutionSHA256      string          `json:"execution_sha256"`
	ReportSHA256         string          `json:"report_sha256"`
	SourceEnvelopeSHA256 string          `json:"source_envelope_sha256"`
	SystemImpactStatus   string          `json:"system_impact_status"`
	TestScope            string          `json:"test_scope"`
}

// This fixture-only joint witness includes the exact static assessment and
// actual command observation. It is not a product gate or an execution receipt.
func sealEmployeeAssessmentExecutionBinding(t *testing.T, before, after employeeObservedSource, assessment, execution []byte) []byte {
	t.Helper()
	if err := matchEmployeeAssessmentExecutionCapture(before, after, assessment, execution); err != nil {
		t.Fatal(err)
	}
	value := employeeAssessmentExecutionBinding{
		APIVersion: employeeAssessmentExecutionAPI, Assessment: assessment, AssessmentSHA256: rawDigest(assessment),
		Authorization: "none", Canonicalization: commandcontract.Canonicalization, Execution: execution, ExecutionSHA256: rawDigest(execution),
		SourceEnvelopeSHA256: before.projectEnvelopeSHA256, SystemImpactStatus: "unknown", TestScope: "synthetic_employee_only",
	}
	preimage, err := encodeCanonicalWithin(value, employeeAssessmentExecutionMax)
	if err != nil {
		t.Fatal(err)
	}
	value.ReportSHA256 = domainDigest(employeeAssessmentExecutionDomain, preimage)
	wire, err := encodeCanonicalWithin(value, employeeAssessmentExecutionMax)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func matchEmployeeAssessmentExecutionCapture(before, after employeeObservedSource, assessment, execution []byte) error {
	if !before.sameStableSource(after) || len(assessment) == 0 || len(assessment) > maxAssessmentWireBytes ||
		len(execution) == 0 || len(execution) > maxWireBytes {
		return fmt.Errorf("execution assessment endpoints differ or input is outside bounds")
	}
	capture, err := sourceevidence.Decode(before.projectJSON)
	if err != nil {
		return fmt.Errorf("execution assessment original capture is invalid: %w", err)
	}
	anchor := capture.Anchor()
	var static deletionAssessment
	if json.Unmarshal(assessment, &static) != nil || static.APIVersion != assessmentAPI || static.Atomic ||
		static.Authorization != "none" || static.SystemImpactStatus != "unknown" || !static.RequiresInvestigation ||
		static.Canonicalization != commandcontract.Canonicalization || static.FreshnessStatus != "unknown" ||
		static.Capture != anchor || anchor.EnvelopeSHA256 != before.projectEnvelopeSHA256 ||
		anchor.ManifestSHA256 != before.projectManifestSHA256 {
		return fmt.Errorf("source assessment does not describe the exact non-authoritative execution capture")
	}
	if !matchesEmployeeJointReportSeal(static, assessment, static.ReportSHA256, assessmentDomain) {
		return fmt.Errorf("source assessment is not exactly sealed")
	}
	return verifyEmployeeJointCommand(before, after, execution)
}

func verifyEmployeeJointCommand(before, after employeeObservedSource, raw []byte) error {
	var report observedEmployeeExecutionReport
	if json.Unmarshal(raw, &report) != nil || report.APIVersion != employeeExecutionBindingAPI || report.Atomic ||
		report.Authorization != "none" || report.TestScope != "synthetic_employee_only" ||
		report.Canonicalization != commandcontract.Canonicalization || !slices.Equal(report.NamedPasses, employeeExpectedTestNames()) ||
		report.PreSourceEnvelopeSHA256 != before.projectEnvelopeSHA256 || report.PostSourceEnvelopeSHA256 != after.projectEnvelopeSHA256 ||
		report.SourceManifestSHA256 != before.projectManifestSHA256 || report.SourceStability != "matched_at_endpoints" ||
		report.ExternalToolchainStatus != "not_verified" || report.SystemImpactStatus != "unknown" ||
		report.CommandObservationSHA256 != rawDigest(report.CommandObservation) ||
		!matchesEmployeeJointReportSeal(report, raw, report.ReportSHA256, employeeExecutionBindingDomain) {
		return fmt.Errorf("command report is not a sealed non-authoritative witness to the exact assessment capture")
	}
	var observation commandcontract.Observation
	if json.Unmarshal(report.CommandObservation, &observation) != nil || observation.EvidenceType != "test_run" ||
		observation.Source.SourceRevision != before.revision || observation.Source.SourceTreeSHA256 != before.treeSHA256 ||
		observation.Command.CWD != "forge-core" || !slices.Equal(observation.Command.Argv, employeeObservedArgv()) ||
		observation.Command.StdinBytes != 0 || observation.Command.TimeoutMS == nil ||
		*observation.Command.TimeoutMS != employeeObservationTimeout.Milliseconds() ||
		!employeeJointStreamsComplete(observation.Streams) ||
		observation.Termination.ExitCode == nil || *observation.Termination.ExitCode != 0 {
		return fmt.Errorf("native observation lacks the expected completed test-run source scope")
	}
	canonical, err := commandcontract.CanonicalObservationJSON(observation)
	if err != nil || !bytes.Equal(canonical, report.CommandObservation) {
		return fmt.Errorf("native test-run observation is not exact canonical JSON")
	}
	return nil
}

func employeeJointStreamsComplete(streams commandcontract.Streams) bool {
	for _, stream := range []commandcontract.Stream{streams.Stdout, streams.Stderr, streams.Combined} {
		if stream.Bytes < 0 || stream.Bytes > employeeObservationMax || stream.RetainedBytes != stream.Bytes {
			return false
		}
	}
	return streams.Stdout.Bytes > 0
}

func matchesEmployeeJointReportSeal(value any, raw []byte, seal, domain string) bool {
	if !validDigest(seal) {
		return false
	}
	canonical, err := encodeCanonicalWithin(value, employeeAssessmentExecutionMax)
	if err != nil || !bytes.Equal(canonical, raw) {
		return false
	}
	// Both owning report shapes are closed and have exactly one top-level
	// report_sha256. Clear it with the concrete shape, never by textual replace.
	switch current := value.(type) {
	case deletionAssessment:
		current.ReportSHA256 = ""
		value = current
	case observedEmployeeExecutionReport:
		current.ReportSHA256 = ""
		value = current
	default:
		return false
	}
	preimage, err := encodeCanonicalWithin(value, employeeAssessmentExecutionMax)
	return err == nil && domainDigest(domain, preimage) == seal
}
