package deletionimpact

import (
	"encoding/json"
	"testing"

	commandcontract "forgeos/forge-core/internal/commandobservationevidencecontract"
)

func assertEmployeeExecutionRejectsCaptureSplices(t *testing.T, before, after employeeObservedSource, assessment, execution []byte) {
	t.Helper()
	t.Run("reject_separately_valid_assessment", func(t *testing.T) {
		_, _, otherRequest := newLinkedEmployeeFixture(t)
		other, err := BuildAssessment(otherRequest)
		if err != nil || ReplayAssessment(other, otherRequest) != nil {
			t.Fatalf("independent counterexample must be a valid assessment: %v", err)
		}
		if matchEmployeeAssessmentExecutionCapture(before, after, other, execution) == nil {
			t.Fatal("independently valid assessment from another capture was joined")
		}
	})
	t.Run("reject_resealed_foreign_command_tree", func(t *testing.T) {
		forged := employeeResealNativeObservationForNegative(t, execution, func(cmd *commandcontract.Observation) {
			cmd.Source.SourceTreeSHA256 = rawDigest([]byte("other source tree"))
		})
		if matchEmployeeAssessmentExecutionCapture(before, after, assessment, forged) == nil {
			t.Fatal("re-sealed command for another native source tree was joined")
		}
	})
	t.Run("reject_resealed_incomplete_named_cases", func(t *testing.T) {
		forged := employeeResealExecutionForNegative(t, execution, func(report *observedEmployeeExecutionReport) {
			report.NamedPasses = report.NamedPasses[:len(report.NamedPasses)-1]
		})
		if matchEmployeeAssessmentExecutionCapture(before, after, assessment, forged) == nil {
			t.Fatal("re-sealed incomplete test case names were joined")
		}
	})
	t.Run("reject_resealed_truncated_stream", func(t *testing.T) {
		forged := employeeResealNativeObservationForNegative(t, execution, func(cmd *commandcontract.Observation) {
			cmd.Streams.Stdout.RetainedBytes = 0
			cmd.Streams.Stdout.RetainedSHA256 = rawDigest(nil)
		})
		if matchEmployeeAssessmentExecutionCapture(before, after, assessment, forged) == nil {
			t.Fatal("re-sealed command with incomplete retained stdout was joined")
		}
	})
}

func employeeResealNativeObservationForNegative(t *testing.T, original []byte, mutate func(*commandcontract.Observation)) []byte {
	t.Helper()
	return employeeResealExecutionForNegative(t, original, func(report *observedEmployeeExecutionReport) {
		var cmd commandcontract.Observation
		if err := json.Unmarshal(report.CommandObservation, &cmd); err != nil {
			t.Fatal(err)
		}
		mutate(&cmd)
		raw, err := commandcontract.CanonicalObservationJSON(cmd)
		if err != nil {
			t.Fatal(err)
		}
		report.CommandObservation, report.CommandObservationSHA256 = raw, rawDigest(raw)
	})
}

func employeeResealExecutionForNegative(t *testing.T, original []byte, mutate func(*observedEmployeeExecutionReport)) []byte {
	t.Helper()
	var report observedEmployeeExecutionReport
	if err := json.Unmarshal(original, &report); err != nil {
		t.Fatal(err)
	}
	mutate(&report)
	report.ReportSHA256 = ""
	report.ReportSHA256 = domainDigest(employeeExecutionBindingDomain, employeeObservationJSON(t, report))
	return employeeObservationJSON(t, report)
}
