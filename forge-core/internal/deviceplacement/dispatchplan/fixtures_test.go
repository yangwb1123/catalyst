package dispatchplan

import (
	"bytes"
	"encoding/json"
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementlocalrunner "forgeos/forge-core/internal/deviceplacement/localrunner"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
	"testing"
)

// Existing fixture builders retained locally after the capability split.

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

func validRequest() placementbase.Request {
	return placementbase.Request{
		SchemaVersion: placementbase.RequestSchemaVersion, EvaluatedAtMS: 1800000000000,
		Owner: validOwnerTuple(), MaxSnapshotAgeMS: 60000,
		Requirements: placementbase.Requirements{
			OS: "linux", Architecture: "amd64", MinCPUCores: 4,
			MinMemoryBytes: 8 << 30, MinStorageBytes: 20 << 30, Runtime: "oci",
			GPU: placementbase.GPURequirement{}, DataResidencyZones: []string{"us-west"},
			MinimumTrustZone: "standard", SandboxFloor: "container", ConcurrencySlots: 1,
		},
		Devices: []placementbase.Device{validDevice("device-1")},
	}
}

func validDevice(id string) placementbase.Device {
	return placementbase.Device{
		DeviceID: id, Owner: validOwnerTuple(), ApprovalState: "approved", CordonState: "clear",
		Liveness: "online", SnapshotObservedAtMS: 1799999999000, LeaseExpiresAtMS: 1800000060000,
		OS: "linux", Architecture: "amd64", AvailableCPUCores: 8,
		AvailableMemoryBytes: 16 << 30, AvailableStorage: 100 << 30, Runtimes: []string{"oci"},
		GPU: placementbase.GPUDeclaration{}, DataResidencyZones: []string{"us-west"}, TrustZone: "standard",
		SandboxLevels: []string{"container", "microvm"}, ConcurrencyLimit: 4, ActiveConcurrency: 1,
	}
}

func validOwnerTuple() placementowner.Owner {
	return placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
}
