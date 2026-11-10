package evidence

import (
	"bytes"
	"encoding/json"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementreceipts "forgeos/forge-core/internal/deviceplacement/receipts"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
)

// Existing fixture builders retained locally after the capability split.

func sessionRunnerReceiptRequest() placementreceipts.SessionRunnerReceiptObservationRequest {
	return placementreceipts.SessionRunnerReceiptObservationRequest{
		Owner:          placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"},
		ConversationID: "conversation-001",
		PromptID:       "prompt-001",
		RunID:          "run-001",
		Intent: placementrunner.RunnerExecutionIntentObservation{
			SchemaVersion: placementrunner.RunnerExecutionIntentSchemaVersion, EvaluationMode: placementrunner.RunnerExecutionIntentEvaluationMode,
			Owner:          placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"},
			ConversationID: "conversation-001", PromptID: "prompt-001", RunID: "run-001",
			AttemptID: "attempt-001", CommandID: "command-001", TargetID: "runner-1",
			CommandSHA256:  "42ed02a535113450e6f2cc757fb9b4e2cce6143724274191bbae159e9ea8de7a",
			IdempotencyKey: "run-001:attempt-001:command-001", PromptRunBindingValid: true,
			RunnerCommandBindingValid: true, PreviewOnly: true, SelectedTargetID: nil,
			Authority: placementrunner.RunnerExecutionIntentAuthority{},
		},
		Receipt: placementrunner.RunnerTerminalReceiptObservation{
			SchemaVersion: placementrunner.RunnerTerminalReceiptSchemaVersion, EvaluationMode: placementrunner.RunnerTerminalReceiptEvaluationMode,
			CommandID: "command-001", CommandSHA256: "42ed02a535113450e6f2cc757fb9b4e2cce6143724274191bbae159e9ea8de7a",
			AttemptID: "attempt-001", TargetID: "runner-1", DispositionKind: "completed", ObservedAtMS: 300,
			ReceiptValid: true, PreviewOnly: true, Uncertain: false, ReconciliationRequired: false,
			ManualReviewRequired: false, AutomaticRetry: false, FollowUp: "none", Authority: placementrunner.RunnerTerminalReceiptAuthority{},
		},
	}
}

func jsonEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}
