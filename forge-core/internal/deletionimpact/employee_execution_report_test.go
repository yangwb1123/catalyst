package deletionimpact

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	commandcontract "forgeos/forge-core/internal/commandobservationevidencecontract"
	"forgeos/forge-core/internal/execbound"
)

const (
	employeeExecutionBindingAPI    = "forgeos.test.source-bound-employee-execution/v1"
	employeeExecutionBindingDomain = "forgeos.test.source-bound-employee-execution.v1\x00"
	employeeExecutionEnvDomain     = "forgeos.test.employee-execution-environment.v1\x00"
	employeeExecutionToolDomain    = "forgeos.test.employee-execution-local-go.v1\x00"
)

type observedEmployeeExecutionReport struct {
	APIVersion               string          `json:"api_version"`
	Atomic                   bool            `json:"atomic"`
	Authorization            string          `json:"authorization"`
	Canonicalization         string          `json:"canonicalization"`
	CommandObservation       json.RawMessage `json:"command_observation"`
	CommandObservationSHA256 string          `json:"command_observation_sha256"`
	ExternalToolchainStatus  string          `json:"external_toolchain_status"`
	NamedPasses              []string        `json:"named_passes"`
	PostSourceEnvelopeSHA256 string          `json:"post_source_envelope_sha256"`
	PreSourceEnvelopeSHA256  string          `json:"pre_source_envelope_sha256"`
	ReportSHA256             string          `json:"report_sha256"`
	SourceManifestSHA256     string          `json:"source_manifest_sha256"`
	SourceStability          string          `json:"source_stability"`
	SystemImpactStatus       string          `json:"system_impact_status"`
	TestScope                string          `json:"test_scope"`
}

func sealEmployeeExecutionReport(t *testing.T, before, after employeeObservedSource, tool observedEmployeeGo,
	env, argv []string, observed execbound.ObservedResult, names []string) []byte {
	t.Helper()
	observation := employeeCommandObservation(t, before, tool, env, argv, observed)
	value := observedEmployeeExecutionReport{
		APIVersion: employeeExecutionBindingAPI, Authorization: "none", Canonicalization: commandcontract.Canonicalization,
		CommandObservation: observation, CommandObservationSHA256: rawDigest(observation),
		ExternalToolchainStatus: "not_verified", NamedPasses: names,
		PostSourceEnvelopeSHA256: after.projectEnvelopeSHA256, PreSourceEnvelopeSHA256: before.projectEnvelopeSHA256,
		SourceManifestSHA256: before.projectManifestSHA256, SourceStability: "matched_at_endpoints",
		SystemImpactStatus: "unknown", TestScope: "synthetic_employee_only",
	}
	value.ReportSHA256 = domainDigest(employeeExecutionBindingDomain, employeeObservationJSON(t, value))
	return employeeObservationJSON(t, value)
}

func employeeCommandObservation(t *testing.T, source employeeObservedSource, tool observedEmployeeGo,
	env, argv []string, result execbound.ObservedResult) []byte {
	t.Helper()
	timeout := employeeObservationTimeout.Milliseconds()
	toolIdentity := struct {
		Bytes  int64  `json:"bytes"`
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	}{Bytes: tool.bytes, Path: tool.path, SHA256: tool.sha256}
	value := commandcontract.Observation{
		APIVersion: commandcontract.ObservationAPIVersion, Canonicalization: commandcontract.Canonicalization,
		Command: commandcontract.Command{
			Argv: argv, CWD: "forge-core", EnvironmentSHA256: domainDigest(employeeExecutionEnvDomain, employeeObservationJSON(t, env)),
			StdinSHA256: rawDigest(nil), TimeoutMS: &timeout, ToolSnapshotSHA256: domainDigest(employeeExecutionToolDomain, employeeObservationJSON(t, toolIdentity)),
		},
		EvidenceType: "test_run", StartedAtUnixMS: result.Execution.StartedAt.UnixMilli(), EndedAtUnixMS: result.Execution.EndedAt.UnixMilli(),
		Producer: commandcontract.Producer{ProducerID: "forgeos.synthetic-employee-execution", ProducerType: "tool", ProducerVersion: "v1",
			RunID: "employee-execution-" + source.revision},
		Source: commandcontract.Source{SourceRevision: source.revision, SourceTreeSHA256: source.treeSHA256},
		Streams: commandcontract.Streams{Combined: employeeObservedStream(result.Combined),
			Stdout: employeeObservedStream(result.Stdout), Stderr: employeeObservedStream(result.Stderr)},
		Termination: commandcontract.Termination{Kind: "exited", ExitCode: result.Execution.ExitCode},
	}
	wire, err := commandcontract.CanonicalObservationJSON(value)
	if err != nil {
		t.Fatalf("native command observation rejected actual synthetic execution: %v", err)
	}
	return wire
}

func employeeObservedStream(stream execbound.StreamObservation) commandcontract.Stream {
	return commandcontract.Stream{Bytes: int64(stream.Bytes), RetainedBytes: int64(len(stream.Retained)),
		SHA256: hex.EncodeToString(stream.SHA256[:]), RetainedSHA256: hex.EncodeToString(stream.RetainedSHA256[:])}
}

func employeeObservationJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := encodeCanonical(value)
	if err != nil {
		t.Fatal("cannot encode bounded employee execution observation")
	}
	return encoded
}
