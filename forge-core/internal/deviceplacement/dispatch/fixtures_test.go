package dispatch

import (
	placementlocalrunner "forgeos/forge-core/internal/deviceplacement/localrunner"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"testing"
)

// Existing fixture builders retained locally after the capability split.

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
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
