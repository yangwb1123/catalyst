//go:build linux && !android

package appserver

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRunConfiguredServerKeepsObservationCandidatesClosed(t *testing.T) {
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	config := closedProductionCandidateConfig(t, issuer, ssoClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready, client := startClosedProductionCandidateServer(t, ctx, cancel, config)
	for _, test := range closedProductionObservationRoutes() {
		t.Run(test.name, func(t *testing.T) {
			request, err := http.NewRequest(test.method, ready.Listen+test.path, strings.NewReader(test.body))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Authorization", "Bearer "+token)
			if test.contentType != "" {
				request.Header.Set("Content-Type", test.contentType)
			}
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusNotFound || string(body) != string(notFoundBody) {
				t.Fatalf("configured production route status=%d body=%q", response.StatusCode, body)
			}
			assertContractHeaders(t, response.Header, len(notFoundBody), "")
		})
	}
}

type closedProductionObservationRoute struct {
	name, method, path, body, contentType string
}

func closedProductionObservationRoutes() []closedProductionObservationRoute {
	return []closedProductionObservationRoute{
		{name: "placement preview", method: http.MethodPost, path: devicePlacementPreviewPath, body: `{}`, contentType: "application/json"},
		{name: "session device observation", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/device-observation/preview", body: `{}`, contentType: "application/json"},
		{name: "runner receipt observation", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-receipt-observation/preview", body: `{}`, contentType: "application/json"},
		{name: "runner receipt history", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-receipt-history/preview", body: `{}`, contentType: "application/json"},
		{name: "runner reconciliation projection", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-reconciliation/preview", body: `{}`, contentType: "application/json"},
		{name: "local Runner preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/run-intents/intent-1/execution-readiness-preview", body: `{}`, contentType: "application/json"},
		{name: "Run Attempt lease dispatch preflight", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/attempt-lease-dispatch-preflight/preview", body: `{}`, contentType: "application/json"},
		{name: "Run observed", method: http.MethodGet, path: "/api/v1/conversations/conversation-1/runs/run-1/observation"},
		{name: "execution consent preview", method: http.MethodGet, path: "/api/v1/conversations/conversation-1/execution-consents"},
		{name: "execution consent grant", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/execution-consents", body: `{}`, contentType: "application/json"},
		{name: "pending run intent list", method: http.MethodGet, path: "/api/v1/conversations/conversation-1/run-intents"},
		{name: "pending run intent submit", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/run-intents", body: `{}`, contentType: "application/json"},
		{name: "pending run intent timeline", method: http.MethodGet, path: "/api/v1/conversations/conversation-1/run-intents/intent-1/timeline"},
		{name: "execution consent revoke", method: http.MethodDelete, path: "/api/v1/execution-consents/grant-1"},
		{name: "runner execution-intent preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-execution-intent/preview", body: `{}`, contentType: "application/json"},
		{name: "runner dispatch-plan preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-dispatch-plan-preview", body: `{}`, contentType: "application/json"},
		{name: "runner dispatch-admission preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-dispatch-admission/preview", body: `{}`, contentType: "application/json"},
		{name: "runner transport-admission preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-transport-admission/preview", body: `{}`, contentType: "application/json"},
		{name: "runner execution-boundary preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-execution-boundary/preview", body: `{}`, contentType: "application/json"},
		{name: "runner attempt-boundary preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/runner-attempt-boundary/preview", body: `{}`, contentType: "application/json"},
		{name: "execution reconciliation preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/execution-reconciliation/preview", body: `{}`, contentType: "application/json"},
		{name: "execution evidence preview", method: http.MethodPost, path: "/api/v1/conversations/conversation-1/runs/run-1/execution-evidence/preview", body: `{}`, contentType: "application/json"},
		{name: "scheduler selection preview", method: http.MethodPost, path: schedulerSelectionPreviewPath, body: `{}`, contentType: "application/json"},
		{name: "scheduler lease claim", method: http.MethodPost, path: schedulerSelectionLeasePath, body: `{}`, contentType: "application/json"},
		{name: "scheduler lease renewal", method: http.MethodPost, path: schedulerSelectionLeaseRenewalPath, body: `{}`, contentType: "application/json"},
		{name: "scheduler lease release", method: http.MethodPost, path: schedulerSelectionLeaseReleasePath, body: `{}`, contentType: "application/json"},
	}
}
