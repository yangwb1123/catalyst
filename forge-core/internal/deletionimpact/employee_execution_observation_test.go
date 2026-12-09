package deletionimpact

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"forgeos/forge-core/internal/execbound"
)

const (
	employeeObservationTimeout = 150 * time.Second
	employeeObservationMax     = 1 << 20
	employeeObservedTestFilter = `^TestSyntheticEmployee(Lifecycle|AuditFailureRollsBack|RetentionDeadlineBoundaryAndHold|RetentionIncompleteEvidence)$`
)

func employeeObservedArgv() []string {
	return []string{"go", "test", "-json", "-count=1", "-mod=readonly", "-run", employeeObservedTestFilter,
		"./internal/deletionimpact/employeescenario"}
}

// This opt-in test observes only the fixed synthetic case in a new Git corpus.
// Ordinary Go tests continue to exercise the scenario directly. Neither this
// observation nor a passed named case constitutes a formal acceptance verdict.
func TestObserveSyntheticEmployeeExecution(t *testing.T) {
	if os.Getenv("FORGE_OBSERVE_EMPLOYEE_EXECUTION") != "1" {
		t.Skip("not_executed: set FORGE_OBSERVE_EMPLOYEE_EXECUTION=1 for the source-bound process observation")
	}
	if runtime.GOOS != "linux" {
		t.Fatal("employee execution observation requires Linux source capture and fixture SQLite registration")
	}
	corpus := prepareEmployeeObservedCorpus(t)
	tool := employeeObservedGo(t)
	env := employeeObservedEnvironment(t, tool.path)
	requireEmployeeTelemetryOff(t, corpus.root, tool.path, env)
	before, assessmentRequest, assessment := bindEmployeeAssessmentForExecution(t, corpus)
	argv := employeeObservedArgv()
	value := execbound.RunObserved(t.Context(), argv, execbound.Options{
		Timeout: employeeObservationTimeout, MaxOutputBytes: employeeObservationMax,
	}, execbound.CaptureSplit, execbound.Spec{
		Dir: filepath.Join(corpus.root, "forge-core"), Env: env, ExecutablePath: tool.path,
	}, execbound.ObservationOptions{})
	after := corpus.capture(t)
	if !before.sameStableSource(after) || tool != employeeObservedGo(t) {
		t.Fatal("fixture source or top-level Go executable changed across the observation")
	}
	requireEmployeeObservedProcess(t, value)
	names, err := requireEmployeeNamedTestPasses(value.Stdout.Retained)
	if err != nil {
		t.Fatalf("employee JSON transcript cannot prove named tests: %v", err)
	}
	raw := sealEmployeeExecutionReport(t, before, after, tool, env, argv, value, names)
	assertEmployeeExecutionRejectsCaptureSplices(t, before, after, assessment, raw)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if err := ReplayAssessment(assessment, assessmentRequest); err != nil {
		t.Fatalf("cold replay of the assessment from the execution capture: %v", err)
	}
	binding := sealEmployeeAssessmentExecutionBinding(t, before, after, assessment, raw)
	// These are sanitized semantic records and hashes, not child output.
	t.Log(string(raw))
	t.Log(string(binding))
}

func requireEmployeeTelemetryOff(t *testing.T, root, tool string, env []string) {
	t.Helper()
	probe := execbound.RunObserved(t.Context(), []string{"go", "env", "GOTELEMETRY"}, execbound.Options{
		Timeout: 10 * time.Second, MaxOutputBytes: 4096,
	}, execbound.CaptureSplit, execbound.Spec{Dir: root, Env: env, ExecutablePath: tool}, execbound.ObservationOptions{})
	run := probe.Execution
	if !run.Started || run.Termination != execbound.TerminationExited || !run.DrainComplete ||
		run.ExitCode == nil || *run.ExitCode != 0 || probe.Stdout.Bytes != uint64(len(probe.Stdout.Retained)) ||
		!bytes.Equal(probe.Stdout.Retained, []byte("off\n")) || probe.Stderr.Bytes != 0 {
		t.Fatal("installed Go did not confirm disabled telemetry in the fixture environment")
	}
}

func requireEmployeeObservedProcess(t *testing.T, value execbound.ObservedResult) {
	t.Helper()
	run := value.Execution
	if !run.Started || run.Termination != execbound.TerminationExited || !run.DrainComplete ||
		run.ExitCode == nil || *run.ExitCode != 0 || !run.EndedAt.After(run.StartedAt) {
		t.Fatalf("fixed employee test did not complete successfully (termination=%s)", run.Termination)
	}
	for _, stream := range []execbound.StreamObservation{value.Stdout, value.Stderr, value.Combined} {
		if stream.CountOverflow || stream.Bytes != uint64(len(stream.Retained)) ||
			stream.Bytes > employeeObservationMax || stream.SHA256 != stream.RetainedSHA256 ||
			!bytes.Equal(stream.SHA256[:], employeeObservationDigest(stream.Retained)) {
			t.Fatal("fixed employee test output was truncated or did not match its observed stream digest")
		}
	}
}
