package dispatchplan

import (
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func validSessionRunnerIntentObservation(observation placementrunner.RunnerExecutionIntentObservation) bool {
	return observation.SchemaVersion == placementrunner.RunnerExecutionIntentSchemaVersion &&
		observation.EvaluationMode == placementrunner.RunnerExecutionIntentEvaluationMode &&
		(observation.Owner).Valid() &&
		validSessionIdentifier(observation.ConversationID) &&
		validSessionIdentifier(observation.PromptID) &&
		validSessionIdentifier(observation.RunID) &&
		validSessionIdentifier(observation.AttemptID) &&
		validSessionIdentifier(observation.CommandID) &&
		validSessionIdentifier(observation.TargetID) &&
		validRunnerDigest(observation.CommandSHA256) &&
		observation.IdempotencyKey == observation.RunID+":"+observation.AttemptID+":"+observation.CommandID &&
		observation.PromptRunBindingValid && observation.RunnerCommandBindingValid &&
		observation.PreviewOnly && observation.SelectedTargetID == nil &&
		observation.Authority == (placementrunner.RunnerExecutionIntentAuthority{})
}

func validSessionIdentifier(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for index, char := range value {
		if index == 0 {
			if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
				return false
			}
			continue
		}
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._:+/-", char)) {
			return false
		}
	}
	return true
}

func validRunStatus(status string) bool {
	switch status {
	case "nonterminal", "completed", "cancelled", "limit_exceeded", "failed":
		return true
	default:
		return false
	}
}

func validRunnerDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}
