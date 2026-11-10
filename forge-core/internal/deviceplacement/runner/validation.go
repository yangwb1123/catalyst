package runner

import (
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func validPromptReceipt(receipt placementsession.RunIntentPromptReceipt, conversationID string) bool {
	return validSessionIdentifier(receipt.PromptID) && receipt.ConversationID == conversationID &&
		receipt.Role == "user" && receipt.AcceptedAtMS >= 0 && receipt.AcceptedAtMS <= maxSafeIntegerMS &&
		validSessionIdentifier(receipt.IntentID) && validSessionIdentifier(receipt.InitialEventID) &&
		receipt.InitialEventSequence == 1 && receipt.InitialEventType == "submitted"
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

func validRunReference(run placementsession.RunIntentRunReference, prompt placementsession.RunIntentPromptReceipt, conversationID string) bool {
	return validSessionIdentifier(run.RunID) && run.ConversationID == conversationID &&
		run.PromptID == prompt.PromptID && run.CreatedAtMS >= prompt.AcceptedAtMS &&
		run.LatestSequence > 0 && run.LatestSequence <= uint64(maxSafeIntegerMS) &&
		run.CreatedAtMS <= maxSafeIntegerMS && validRunStatus(run.Status)
}

func validRunStatus(status string) bool {
	switch status {
	case "nonterminal", "completed", "cancelled", "limit_exceeded", "failed":
		return true
	default:
		return false
	}
}
