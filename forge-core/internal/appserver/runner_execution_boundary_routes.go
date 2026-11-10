package appserver

import (
	"encoding/json"
	"errors"
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventoryleasefiles "forgeos/forge-core/internal/deviceinventory/leasefiles"
	"forgeos/forge-core/internal/deviceplacement"
	placementdispatch "forgeos/forge-core/internal/deviceplacement/dispatch"
	"forgeos/forge-core/internal/executionlease"
	"forgeos/forge-core/internal/executionleaseregistry"
	"net/http"
	"net/url"
	"strings"
)

// runnerExecutionBoundaryPath is an owner-authenticated, metadata-only
// projection. It is mounted only when the server itself has an accepted
// EXECUTE/P4 activation and an independent Runner authority decision.
const runnerExecutionBoundaryPath = "/api/v1/conversations/%s/runs/%s/runner-execution-boundary/preview"

type runnerExecutionBoundaryConfig struct {
	Enabled      bool
	RegistryPath string
	Now          devicePlacementRegistryCandidateClock
	Activation   devicefabricgate.Request
	Authority    devicefabricgate.RunnerAuthorityConfig
	Backend      conversationBackend
}

func newRunnerExecutionBoundaryRoutes(config *runnerExecutionBoundaryConfig) http.Handler {
	if config == nil || !config.Enabled || config.RegistryPath == "" || config.Now == nil {
		return http.HandlerFunc(serveDisabledRunnerExecutionBoundary)
	}
	gate := devicefabricgate.EvaluateRunnerExecution(devicefabricgate.RunnerExecutionGateRequest{
		Activation: config.Activation,
		Authority:  config.Authority,
	})
	if !gate.Allowed {
		return http.HandlerFunc(serveDisabledRunnerExecutionBoundary)
	}
	return authn.RequireScopes(http.HandlerFunc(runnerExecutionBoundaryHandler{
		registryPath: config.RegistryPath,
		now:          config.Now,
		activation:   config.Activation,
		authority:    config.Authority,
		backend:      config.Backend,
	}.serveHTTP), runnerTransportAdmissionScope)
}

func serveDisabledRunnerExecutionBoundary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusNotFound, notFoundBody)
}

type runnerExecutionBoundaryHandler struct {
	registryPath string
	now          devicePlacementRegistryCandidateClock
	activation   devicefabricgate.Request
	authority    devicefabricgate.RunnerAuthorityConfig
	backend      conversationBackend
}

func (handler runnerExecutionBoundaryHandler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	conversationID, runID, ok := runnerExecutionBoundaryPathIDs(r.URL.EscapedPath())
	if !ok {
		writeConversationError(w, r, http.StatusNotFound, "not_found", "route not found")
		return
	}
	if r.URL.ForceQuery || r.URL.RawQuery != "" {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_query", "Runner execution boundary does not accept query parameters")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeConversationError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	var request placementdispatch.RunnerExecutionBoundaryPreviewRequest
	body, err := readStrictConversationJSON(w, r, &request)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	if !hasExactRequiredFields(body,
		"owner", "conversation_id", "run_id", "attempt_id", "attempt_state",
		"command", "transport", "expected_payload_sha256", "controls",
	) {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "Runner execution boundary request is invalid")
		return
	}
	owner, ok := authenticatedSessionOwner(r)
	if !ok {
		writeConversationError(w, r, http.StatusUnauthorized, "invalid_token", "authentication is required")
		return
	}
	declaredOwner := sessionOwner{Issuer: request.Owner.Issuer, Subject: request.Owner.Subject, TenantID: request.Owner.TenantID}
	if declaredOwner != owner {
		writeConversationError(w, r, http.StatusForbidden, "owner_mismatch", "Runner execution boundary owner must match the authenticated principal")
		return
	}
	if request.ConversationID != conversationID || request.RunID != runID ||
		request.AttemptID != request.Command.LeaseProof.AttemptID {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_binding", "Runner execution boundary identities must match the path")
		return
	}
	handler.serveLeasePreview(w, r, request, owner)
}

func (handler runnerExecutionBoundaryHandler) serveLeasePreview(
	w http.ResponseWriter, r *http.Request, request placementdispatch.RunnerExecutionBoundaryPreviewRequest, owner sessionOwner,
) {
	if err := verifyOwnedRunReference(r.Context(), handler.backend, owner, request.ConversationID, request.RunID); err != nil {
		writeOwnedRunReferenceError(w, r, err)
		return
	}
	evaluatedAtMS, err := handler.now(r.Context())
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	if evaluatedAtMS <= 0 || evaluatedAtMS > deviceplacement.MaxSafeIntegerMS {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "Runner execution boundary clock response is invalid")
		return
	}
	registry, err := inventoryleasefiles.NewPersistedExecutionLeaseRegistryFileSetReadAdapter(
		handler.registryPath,
		deviceidentity.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
	)
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	entry, err := registry.Lookup(r.Context(), request.ConversationID, request.RunID, request.AttemptID, executionlease.LeaseProof{
		AttemptID:    request.Command.LeaseProof.AttemptID,
		TargetID:     request.Command.LeaseProof.TargetID,
		Epoch:        request.Command.LeaseProof.Epoch,
		FencingToken: request.Command.LeaseProof.FencingToken,
	})
	if err != nil {
		runnerExecutionBoundaryError(w, r, err)
		return
	}
	handler.writeObservation(w, r, request, entry, uint64(evaluatedAtMS))
}

func (handler runnerExecutionBoundaryHandler) writeObservation(
	w http.ResponseWriter, r *http.Request, request placementdispatch.RunnerExecutionBoundaryPreviewRequest,
	entry executionleaseregistry.RegistryEntry, evaluatedAtMS uint64,
) {
	observation, err := placementdispatch.ObserveRunnerExecutionBoundaryPreview(
		request,
		placementdispatch.RunnerDispatchAdmissionLease{
			TargetID: entry.InstanceID, Epoch: entry.Grant.Epoch,
			IssuedAtMS: entry.Grant.IssuedAtMS, ExpiresAtMS: entry.Grant.ExpiresAtMS,
			Current: true, Active: entry.IsActive(evaluatedAtMS),
		},
		handler.activation, handler.authority, evaluatedAtMS,
	)
	if err != nil || observation.Validate() != nil {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "Runner execution boundary request is invalid")
		return
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "Runner execution boundary response is invalid")
		return
	}
	writeJSON(w, r, http.StatusOK, append(encoded, '\n'))
}

func runnerExecutionBoundaryPathIDs(path string) (string, string, bool) {
	conversationID, suffix, ok := conversationPathSuffix(path)
	if !ok {
		return "", "", false
	}
	parts := strings.Split(suffix, "/")
	if len(parts) != 4 || parts[0] != "runs" || parts[1] == "" ||
		parts[2] != "runner-execution-boundary" || parts[3] != "preview" {
		return "", "", false
	}
	runID, err := url.PathUnescape(parts[1])
	if err != nil || !validExecutionRouteID(runID) {
		return "", "", false
	}
	return conversationID, runID, true
}

func runnerExecutionBoundaryError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, executionleaseregistry.ErrLeaseStale):
		writeConversationError(w, r, http.StatusConflict, "lease_stale", "Runner execution boundary proof is stale")
	case errors.Is(err, executionleaseregistry.ErrLeaseNotFound):
		writeConversationError(w, r, http.StatusConflict, "lease_not_found", "Runner execution boundary proof is not registered")
	default:
		writeConversationBackendError(w, r, err)
	}
}
