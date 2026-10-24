package appserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"forgeos/forge-core/internal/executionleaseregistry"
	"net/http"

	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceinventory"
	"forgeos/forge-core/internal/deviceplacement"
	"forgeos/forge-core/internal/executionlease"
	model "forgeos/forge-core/internal/runtimebridge/model"
)

func (handler schedulerSelectionLeaseReleaseHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.EscapedPath() != schedulerSelectionLeaseReleasePath {
		writeConversationError(w, r, http.StatusNotFound, "not_found", "route not found")
		return
	}
	if r.URL.ForceQuery || r.URL.RawQuery != "" {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_query", "scheduler lease release does not accept query parameters")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeConversationError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	idempotencyKey, err := requestIdempotencyKey(r)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	var request schedulerSelectionLeaseReleaseRequest
	body, err := readStrictConversationJSON(w, r, &request)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	if !hasExactRequiredFields(body, "conversation_id", "run_id", "attempt_id", "target_id", "epoch", "fencing_token") {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease release request is invalid")
		return
	}
	owner, ok := conversationOwner(r)
	if !ok {
		writeConversationError(w, r, http.StatusUnauthorized, "invalid_token", "authentication is required")
		return
	}
	handler.releaseLease(w, r, request, owner, idempotencyKey)
}

func (handler schedulerSelectionLeaseReleaseHandler) releaseLease(
	w http.ResponseWriter, r *http.Request, request schedulerSelectionLeaseReleaseRequest,
	owner model.Owner, idempotencyKey string,
) {
	releasedAtMS, err := handler.now(r.Context())
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	if releasedAtMS <= 0 || releasedAtMS > deviceplacement.MaxSafeIntegerMS {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease release clock response is invalid")
		return
	}
	canonicalRequest, err := json.Marshal(request)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease release request cannot be canonicalized")
		return
	}
	digest := sha256.Sum256(canonicalRequest)
	registry, err := deviceinventory.NewPersistedExecutionLeaseRegistryFileSetWriteAdapter(
		handler.registryPath,
		deviceidentity.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
	)
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	entry, replayed, err := registry.Release(r.Context(), executionleaseregistry.ReleaseRequest{
		ConversationID: request.ConversationID, RunID: request.RunID, AttemptID: request.AttemptID,
		Proof: executionlease.LeaseProof{
			AttemptID: request.AttemptID, TargetID: request.TargetID,
			Epoch: request.Epoch, FencingToken: request.FencingToken,
		},
		IdempotencyKey: idempotencyKey, RequestSHA256: hex.EncodeToString(digest[:]), ReleasedAtMS: uint64(releasedAtMS),
	})
	if err != nil {
		schedulerSelectionLeaseError(w, r, err)
		return
	}
	writeSchedulerSelectionLeaseReleaseResponse(w, r, owner, entry, replayed)
}

func writeSchedulerSelectionLeaseReleaseResponse(
	w http.ResponseWriter, r *http.Request, owner model.Owner, entry executionleaseregistry.RegistryEntry, replayed bool,
) {
	response := schedulerSelectionLeaseReleaseResponse{
		SchemaVersion:  executionleaseregistry.RegistrySchemaVersion,
		EvaluationMode: executionleaseregistry.RegistryReleaseEvaluationMode,
		Owner:          deviceplacement.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		ConversationID: entry.ConversationID, RunID: entry.RunID, AttemptID: entry.AttemptID,
		DeviceID: entry.DeviceID, InstanceID: entry.InstanceID, Epoch: entry.Grant.Epoch,
		ReleasedAtMS: entry.ReleasedAtMS, Replayed: replayed,
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease release response is invalid")
		return
	}
	writeJSON(w, r, http.StatusOK, append(encoded, '\n'))
}

func schedulerSelectionLeaseError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, executionleaseregistry.ErrIdempotencyConflict):
		writeConversationError(w, r, http.StatusConflict, "idempotency_conflict", "idempotency key conflicts with an existing lease")
	case errors.Is(err, executionleaseregistry.ErrTargetReserved):
		writeConversationError(w, r, http.StatusConflict, "target_reserved", "all eligible targets are currently reserved")
	case errors.Is(err, executionleaseregistry.ErrNoEligibleTarget):
		writeConversationError(w, r, http.StatusConflict, "no_eligible_target", "no eligible target is available")
	case errors.Is(err, executionleaseregistry.ErrInvalidClaimRequest):
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease request is invalid")
	case errors.Is(err, executionleaseregistry.ErrInvalidRenewRequest):
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease renewal request is invalid")
	case errors.Is(err, executionleaseregistry.ErrLeaseNotFound):
		writeConversationError(w, r, http.StatusConflict, "lease_not_found", "scheduler lease proof is not registered")
	case errors.Is(err, executionleaseregistry.ErrLeaseStale):
		writeConversationError(w, r, http.StatusConflict, "lease_stale", "scheduler lease proof is stale")
	case errors.Is(err, executionlease.ErrLeaseExpired):
		writeConversationError(w, r, http.StatusConflict, "lease_expired", "scheduler lease has expired")
	case errors.Is(err, executionleaseregistry.ErrInvalidReleaseRequest):
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease release request is invalid")
	case errors.Is(err, executionleaseregistry.ErrLeaseReleased):
		writeConversationError(w, r, http.StatusConflict, "lease_released", "scheduler lease is already released")
	default:
		writeConversationBackendError(w, r, err)
	}
}

func validSchedulerSelectionLeaseOwner(value model.Owner, owner deviceidentity.Owner) bool {
	return value == (model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID})
}
