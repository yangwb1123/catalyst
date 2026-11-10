package placementtests

import (
	"errors"
	"strings"
	"testing"

	"forgeos/forge-core/internal/deviceplacement"
	"forgeos/forge-core/internal/deviceplacement/receipts"
	"forgeos/forge-core/internal/deviceplacement/runner"
	"forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/deviceplacement/validationerror"
)

func TestInvalidDeclarationsPreserveSharedErrorIdentity(t *testing.T) {
	_, decoded := deviceplacement.Decode(strings.NewReader(`{}`))
	_, observed := session.ObserveSessionPlacement(session.SessionPlacementObservationRequest{})
	_, intent := runner.ObserveRunnerExecutionIntent(runner.RunnerExecutionIntentRequest{})
	_, receipt := receipts.ObserveSessionRunnerReceipt(receipts.SessionRunnerReceiptObservationRequest{})
	for name, err := range map[string]error{
		"request": decoded, "session": observed, "intent": intent, "receipt": receipt,
	} {
		t.Run(name, func(t *testing.T) {
			if err != validationerror.ErrInvalidRequest || !errors.Is(err, decoded) {
				t.Fatalf("invalid declaration lost the shared failure: %v", err)
			}
		})
	}
}
