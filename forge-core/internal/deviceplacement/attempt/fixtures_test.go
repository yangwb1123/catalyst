package attempt

import (
	"bytes"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	placementdispatch "forgeos/forge-core/internal/deviceplacement/dispatch"
	placementlocalrunner "forgeos/forge-core/internal/deviceplacement/localrunner"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"forgeos/forge-core/internal/runnertransport"
	"io"
	"testing"
)

// Existing fixture builders retained locally after the capability split.

// secret-scan:ignore — deterministic HMAC fixture, never used outside this test.
const transportAdmissionSecret = "runner-transport-admission-secret"

func transportAdmissionObservation(t *testing.T) runnertransport.Observation {
	t.Helper()
	path := runnerDispatchTransportPath("runner-1")
	payload := []byte(`{"attempt_id":"attempt-1","command_id":"command-1","target_id":"runner-1"}`)
	const timestamp = int64(1_700_000_000)
	const nonce = "transport-admission-1"
	signature, err := runnertransport.Sign(transportAdmissionSecret, "POST", path, timestamp, nonce, payload)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := runnertransport.Verify(transportAdmissionSecret, "POST", path, runnertransport.Envelope{
		TS: timestamp, Nonce: nonce, Sig: signature, Payload: json.RawMessage(payload),
	}, timestamp, runnertransport.NewReplayCache(4))
	if err != nil {
		t.Fatal(err)
	}
	return observation
}

func transportAdmissionRequest(t *testing.T) placementdispatch.RunnerTransportAdmissionRequest {
	t.Helper()
	local := localRunnerPreviewRequest(t)
	transport := transportAdmissionObservation(t)
	return placementdispatch.RunnerTransportAdmissionRequest{
		Owner: local.Intent.Owner, ConversationID: local.Intent.ConversationID,
		RunID: local.Intent.Run.RunID, AttemptID: local.Intent.Binding.AttemptID,
		AttemptState: "accepted", Command: local.Intent.Command,
		Lease: placementdispatch.RunnerDispatchAdmissionLease{
			TargetID: "runner-1", Epoch: 1, IssuedAtMS: 100, ExpiresAtMS: 10_100,
			Current: true, Active: true,
		},
		Transport:             transport,
		ExpectedPayloadSHA256: transport.PayloadSHA256,
		EvaluatedAtMS:         300,
	}
}

func runnerExecutionBoundaryRequest(t *testing.T) placementdispatch.RunnerExecutionBoundaryRequest {
	t.Helper()
	return runnerExecutionBoundaryRequestFromTransport(t, transportAdmissionRequest(t))
}

func rejectDuplicateFields(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := scanValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func runnerExecutionBoundaryRequestFromTransport(t *testing.T, transportRequest placementdispatch.RunnerTransportAdmissionRequest) placementdispatch.RunnerExecutionBoundaryRequest {
	t.Helper()
	dispatch, err := placementdispatch.ObserveRunnerDispatchAdmission(
		placementdispatch.RunnerDispatchAdmissionRequest{
			Owner: transportRequest.Owner, ConversationID: transportRequest.ConversationID,
			RunID: transportRequest.RunID, AttemptID: transportRequest.AttemptID,
			AttemptState: transportRequest.AttemptState, Command: transportRequest.Command,
			EvaluatedAtMS: transportRequest.EvaluatedAtMS,
		}, transportRequest.Lease,
	)
	if err != nil {
		t.Fatal(err)
	}
	transport, err := placementdispatch.ObserveRunnerTransportAdmission(transportRequest)
	if err != nil {
		t.Fatal(err)
	}
	return placementdispatch.RunnerExecutionBoundaryRequest{
		Activation: acceptedRunnerExecutionActivation(),
		Authority: devicefabricgate.RunnerAuthorityConfig{
			Enabled: true, AuthorityID: "runner-authority-1",
			Decision: devicefabricgate.Decision{
				Status: "accepted", AcceptanceID: "runner-authority-acceptance", AcceptedAtUnixMS: 1,
			},
		},
		Dispatch: dispatch, Transport: transport,
		Controls: placementdispatch.RunnerExecutionBoundaryControls{EffectState: "not_started"},
	}
}

func scanValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	if depth > maxJSONDepth {
		return placementerror.ErrInvalidRequest
	}
	if delimiter == '{' {
		return scanObject(decoder, depth)
	}
	if delimiter == '[' {
		return scanArray(decoder, depth)
	}
	return placementerror.ErrInvalidRequest
}

func acceptedRunnerExecutionActivation() devicefabricgate.Request {
	accepted := func(id string) devicefabricgate.Decision {
		return devicefabricgate.Decision{Status: "accepted", AcceptanceID: id, AcceptedAtUnixMS: 1}
	}
	return devicefabricgate.Request{
		Mode:    devicefabricgate.ModeExecute,
		ADR0039: accepted("adr-0039-execute"), ADR0113: accepted("adr-0113-execute"),
		ADR0114: accepted("adr-0114-execute"), P4: accepted("p4-execute"),
		Evidence: devicefabricgate.Evidence{
			CoordinatorOwnerIsolation: true, DeviceIdentityProof: true,
			OwnerApprovalAndRevocation: true, HeartbeatCASAndFreshness: true,
			InventoryOwnerScope: true, DisabledDefaultAndRouteClose: true,
			SecurityReview: true, RunnerIsolation: true, LeaseFencing: true,
			CancellationAndUncertainWork: true, VaultArtifactAuthorization: true,
			AuditOutbox: true,
		},
	}
}

func scanObject(decoder *json.Decoder, depth int) error {
	seen := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		key, valid := token.(string)
		if err != nil || !valid {
			return placementerror.ErrInvalidRequest
		}
		if _, exists := seen[key]; exists {
			return placementerror.ErrInvalidRequest
		}
		seen[key] = struct{}{}
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, '}')
}

func scanArray(decoder *json.Decoder, depth int) error {
	for decoder.More() {
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, ']')
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func consumeClosingDelimiter(decoder *json.Decoder, expected json.Delim) error {
	token, err := decoder.Token()
	if err != nil || token != expected {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func jsonEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func localRunnerPreviewRequest(t *testing.T) placementlocalrunner.LocalRunnerPreviewRequest {
	t.Helper()
	command := placementrunner.RunnerExecutionCommand{
		V: 1, CommandID: "command-1",
		LeaseProof: placementrunner.RunnerExecutionLeaseProof{
			AttemptID: "attempt-1", TargetID: "runner-1", Epoch: 1, FencingToken: "fence-1",
		},
		IdempotencyKey: "run-1:attempt-1:command-1", WorkspaceRef: "workspace-1",
		Argv: []string{"forge-task", "--prompt-ref", "prompt-1"}, TimeoutMS: 5_000, MaxOutputBytes: 65_536,
	}
	digest, err := command.CommandSHA256()
	if err != nil {
		t.Fatal(err)
	}
	return placementlocalrunner.LocalRunnerPreviewRequest{
		Intent: placementrunner.RunnerExecutionIntentRequest{
			Owner:          placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"},
			ConversationID: "conversation-1",
			Prompt: placementsession.RunIntentPromptReceipt{
				PromptID: "prompt-1", ConversationID: "conversation-1", Role: "user", AcceptedAtMS: 100,
				IntentID: "intent-1", InitialEventID: "event-1", InitialEventSequence: 1, InitialEventType: "submitted",
			},
			Run: placementsession.RunIntentRunReference{
				RunID: "run-1", ConversationID: "conversation-1", PromptID: "prompt-1", CreatedAtMS: 100,
				LatestSequence: 1, Status: "nonterminal",
			},
			Binding: placementrunner.RunnerExecutionIntentBinding{
				ConversationID: "conversation-1", PromptID: "prompt-1", RunID: "run-1", AttemptID: "attempt-1",
				CommandID: "command-1", TargetID: "runner-1", CommandSHA256: digest,
				IdempotencyKey: "run-1:attempt-1:command-1",
			},
			Command: command,
		},
		Grant: placementrunner.RunnerTerminalLeaseGrant{
			V: 1, AttemptID: "attempt-1", TargetID: "runner-1", Epoch: 1, FencingToken: "fence-1",
			IssuedAtMS: 100, ExpiresAtMS: 10_100,
		},
		ObservedAtMS: 300,
	}
}

func runnerDispatchTransportPath(targetID string) string {
	return "/api/v1/runners/" + targetID + "/dispatch"
}
