package appserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/deviceidentity"
	inventoryleasefiles "forgeos/forge-core/internal/deviceinventory/leasefiles"
	"forgeos/forge-core/internal/deviceplacement"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	"forgeos/forge-core/internal/executionlease"
	"forgeos/forge-core/internal/executionleaseregistry"
	"net/http"
)

// schedulerSelectionLeasePath is mounted only by the explicitly configured
// EXECUTE+P4 assembly. It creates a durable fenced reservation, but does not
// authorize a command, contact a Runner, or publish an audit event.
const schedulerSelectionLeasePath = "/api/v1/device-placement/scheduler-lease"

const schedulerSelectionLeaseRenewalPath = "/api/v1/device-placement/scheduler-lease/renew"

const schedulerSelectionLeaseReleasePath = "/api/v1/device-placement/scheduler-lease/release"

const schedulerSelectionLeaseScope = "forge:devices:placement:lease"

type schedulerSelectionLeaseConfig struct {
	Enabled      bool
	Source       deviceInventoryReadV2Source
	PolicySource devicePlacementPolicyReadSource
	Now          devicePlacementRegistryCandidateClock
	RegistryPath string
	Backend      conversationBackend
}

type devicePlacementPolicyReadSource interface {
	readOwnedDevicePlacementPolicy(context.Context, sessionOwner) (placementpolicy.PlacementPolicyRegistry, error)
}

type schedulerSelectionLeaseRequest struct {
	ConversationID string                       `json:"conversation_id"`
	RunID          string                       `json:"run_id"`
	AttemptID      string                       `json:"attempt_id"`
	Requirements   deviceplacement.Requirements `json:"requirements"`
	TTLMS          uint64                       `json:"ttl_ms"`
}

type schedulerSelectionLeaseRenewalRequest struct {
	ConversationID string `json:"conversation_id"`
	RunID          string `json:"run_id"`
	AttemptID      string `json:"attempt_id"`
	TargetID       string `json:"target_id"`
	Epoch          uint64 `json:"epoch"`
	FencingToken   string `json:"fencing_token"`
	TTLMS          uint64 `json:"ttl_ms"`
}

type schedulerSelectionLeaseReleaseRequest struct {
	ConversationID string `json:"conversation_id"`
	RunID          string `json:"run_id"`
	AttemptID      string `json:"attempt_id"`
	TargetID       string `json:"target_id"`
	Epoch          uint64 `json:"epoch"`
	FencingToken   string `json:"fencing_token"`
}

type schedulerSelectionLeaseAuthority struct {
	PlacementSelected   bool `json:"placement_selected"`
	ReservationCreated  bool `json:"reservation_created"`
	LeaseIssued         bool `json:"lease_issued"`
	ExecutionAuthorized bool `json:"execution_authorized"`
	DispatchPerformed   bool `json:"dispatch_performed"`
	AuditPublished      bool `json:"audit_published"`
}

type schedulerSelectionLeaseResponse struct {
	SchemaVersion     string                           `json:"schema_version"`
	EvaluationMode    string                           `json:"evaluation_mode"`
	Owner             placementowner.Owner             `json:"owner"`
	ConversationID    string                           `json:"conversation_id"`
	RunID             string                           `json:"run_id"`
	AttemptID         string                           `json:"attempt_id"`
	DeviceID          string                           `json:"device_id"`
	InstanceID        string                           `json:"instance_id"`
	InventoryRevision uint64                           `json:"inventory_revision"`
	Generation        uint64                           `json:"generation"`
	HeartbeatSequence uint64                           `json:"heartbeat_sequence"`
	Grant             executionlease.LeaseGrant        `json:"grant"`
	Replayed          bool                             `json:"replayed"`
	Authority         schedulerSelectionLeaseAuthority `json:"authority"`
}

type schedulerSelectionLeaseReleaseResponse struct {
	SchemaVersion  string                           `json:"schema_version"`
	EvaluationMode string                           `json:"evaluation_mode"`
	Owner          placementowner.Owner             `json:"owner"`
	ConversationID string                           `json:"conversation_id"`
	RunID          string                           `json:"run_id"`
	AttemptID      string                           `json:"attempt_id"`
	DeviceID       string                           `json:"device_id"`
	InstanceID     string                           `json:"instance_id"`
	Epoch          uint64                           `json:"epoch"`
	ReleasedAtMS   uint64                           `json:"released_at_ms"`
	Replayed       bool                             `json:"replayed"`
	Authority      schedulerSelectionLeaseAuthority `json:"authority"`
}

func newSchedulerSelectionLeaseRoutes(config *schedulerSelectionLeaseConfig) http.Handler {
	if config == nil || !config.Enabled || config.Source == nil || config.Now == nil || config.RegistryPath == "" {
		return http.HandlerFunc(serveDisabledSchedulerSelectionLease)
	}
	return authn.RequireScopes(http.HandlerFunc(schedulerSelectionLeaseHandler{
		source: config.Source, policySource: config.PolicySource, now: config.Now, registryPath: config.RegistryPath,
		backend: config.Backend,
	}.serveHTTP), schedulerSelectionLeaseScope)
}

func newSchedulerSelectionLeaseRenewalRoutes(config *schedulerSelectionLeaseConfig) http.Handler {
	if config == nil || !config.Enabled || config.Now == nil || config.RegistryPath == "" {
		return http.HandlerFunc(serveDisabledSchedulerSelectionLeaseRenewal)
	}
	return authn.RequireScopes(http.HandlerFunc(schedulerSelectionLeaseRenewalHandler{
		now: config.Now, registryPath: config.RegistryPath, backend: config.Backend,
	}.serveHTTP), schedulerSelectionLeaseScope)
}

func newSchedulerSelectionLeaseReleaseRoutes(config *schedulerSelectionLeaseConfig) http.Handler {
	if config == nil || !config.Enabled || config.Now == nil || config.RegistryPath == "" {
		return http.HandlerFunc(serveDisabledSchedulerSelectionLeaseRelease)
	}
	return authn.RequireScopes(http.HandlerFunc(schedulerSelectionLeaseReleaseHandler{
		now: config.Now, registryPath: config.RegistryPath,
	}.serveHTTP), schedulerSelectionLeaseScope)
}

func serveDisabledSchedulerSelectionLease(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusNotFound, notFoundBody)
}

func serveDisabledSchedulerSelectionLeaseRenewal(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusNotFound, notFoundBody)
}

func serveDisabledSchedulerSelectionLeaseRelease(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusNotFound, notFoundBody)
}

type schedulerSelectionLeaseHandler struct {
	source       deviceInventoryReadV2Source
	policySource devicePlacementPolicyReadSource
	now          devicePlacementRegistryCandidateClock
	registryPath string
	backend      conversationBackend
}

type schedulerSelectionLeaseRenewalHandler struct {
	now          devicePlacementRegistryCandidateClock
	registryPath string
	backend      conversationBackend
}

type schedulerSelectionLeaseReleaseHandler struct {
	now          devicePlacementRegistryCandidateClock
	registryPath string
}

func (handler schedulerSelectionLeaseHandler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !validSchedulerSelectionLeaseEndpoint(w, r, schedulerSelectionLeasePath, "scheduler lease") {
		return
	}
	idempotencyKey, err := requestIdempotencyKey(r)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	var request schedulerSelectionLeaseRequest
	body, err := readStrictConversationJSON(w, r, &request)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	if !hasExactRequiredFields(body, "conversation_id", "run_id", "attempt_id", "requirements", "ttl_ms") || request.TTLMS == 0 {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease request is invalid")
		return
	}
	owner, ok := authenticatedSessionOwner(r)
	if !ok {
		writeConversationError(w, r, http.StatusUnauthorized, "invalid_token", "authentication is required")
		return
	}
	if err := verifyOwnedRunReference(r.Context(), handler.backend, owner, request.ConversationID, request.RunID); err != nil {
		writeOwnedRunReferenceError(w, r, err)
		return
	}
	placement, evaluatedAtMS, ok := handler.evaluatePlacement(w, r, owner, request.Requirements)
	if !ok {
		return
	}
	handler.claimLease(w, r, owner, request, idempotencyKey, placement, evaluatedAtMS)
}

func (handler schedulerSelectionLeaseHandler) evaluatePlacement(
	w http.ResponseWriter, r *http.Request, owner sessionOwner, requirements deviceplacement.Requirements,
) (placementinventorypolicy.PersistedInventoryPlacementV2Evaluation, int64, bool) {
	var empty placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	evaluatedAtMS, err := handler.now(r.Context())
	if err != nil {
		writeConversationBackendError(w, r, err)
		return empty, 0, false
	}
	if evaluatedAtMS <= 0 || evaluatedAtMS > deviceplacement.MaxSafeIntegerMS {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease clock response is invalid")
		return empty, 0, false
	}
	observation, err := handler.source.readOwnedDeviceInventoryV2(r.Context(), owner)
	if err != nil {
		writeConversationBackendError(w, r, err)
		return empty, 0, false
	}
	if !validDeviceInventoryReadCandidateV2(observation, owner) {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease source response is invalid")
		return empty, 0, false
	}
	placement, ok := handler.evaluateInventoryPlacement(w, r, owner, observation, requirements, evaluatedAtMS)
	return placement, evaluatedAtMS, ok
}

func (handler schedulerSelectionLeaseHandler) evaluateInventoryPlacement(
	w http.ResponseWriter, r *http.Request, owner sessionOwner,
	observation placementinventory.SessionDeviceObservationInventoryV2, requirements deviceplacement.Requirements, evaluatedAtMS int64,
) (placementinventorypolicy.PersistedInventoryPlacementV2Evaluation, bool) {
	evaluationOwner := owner.placementOwner()
	var placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	var err error
	if handler.policySource == nil {
		placement, err = placementinventorypolicy.EvaluatePersistedInventoryObservationV2(
			observation, evaluationOwner, requirements, evaluatedAtMS,
		)
	} else {
		policy, policyErr := handler.policySource.readOwnedDevicePlacementPolicy(r.Context(), owner)
		if policyErr != nil {
			writeConversationBackendError(w, r, policyErr)
			return placement, false
		}
		placement, err = placementinventorypolicy.EvaluatePolicyCompleteInventoryObservationV2(
			observation, policy, evaluationOwner, requirements, evaluatedAtMS,
		)
	}
	if err != nil {
		if errors.Is(err, placementpolicy.ErrPlacementPolicyRegistryBinding) {
			writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler policy source does not match the inventory observation")
			return placement, false
		}
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease request is invalid")
		return placement, false
	}
	return placement, true
}

func schedulerSelectionLeaseCandidates(placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation) []executionleaseregistry.ClaimCandidate {
	candidates := make([]executionleaseregistry.ClaimCandidate, 0, placement.EligibleCandidateCount)
	for _, decision := range placement.Decisions {
		if !decision.MatchesRequirements {
			continue
		}
		candidates = append(candidates, executionleaseregistry.ClaimCandidate{
			DeviceID: decision.DeviceID, InstanceID: decision.InstanceID,
			Revision: decision.Revision, Generation: decision.Generation,
			HeartbeatSequence: decision.HeartbeatSequence,
		})
	}
	return candidates
}

func (handler schedulerSelectionLeaseHandler) claimLease(
	w http.ResponseWriter, r *http.Request, owner sessionOwner, request schedulerSelectionLeaseRequest,
	idempotencyKey string, placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation, evaluatedAtMS int64,
) {
	candidates := schedulerSelectionLeaseCandidates(placement)
	registry, err := inventoryleasefiles.NewPersistedExecutionLeaseRegistryFileSetWriteAdapter(
		handler.registryPath,
		deviceidentity.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
	)
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	// Bind idempotency to the strict decoded request rather than the wire's
	// object-member order. Go, Rust, and Flutter may serialize the same JSON
	// object with different key order while preserving its meaning; retries
	// from another client must still replay the original fenced grant. The
	// strict decoder above has already rejected unknown, duplicate, and
	// trailing fields, so this marshal is the one canonical request image used
	// by every authenticated adapter.
	canonicalRequest, err := json.Marshal(request)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease request cannot be canonicalized")
		return
	}
	requestDigest := sha256.Sum256(canonicalRequest)
	claim, replayed, err := registry.Claim(r.Context(), executionleaseregistry.ClaimRequest{
		ConversationID: request.ConversationID, RunID: request.RunID, AttemptID: request.AttemptID,
		IdempotencyKey: idempotencyKey, RequestSHA256: hex.EncodeToString(requestDigest[:]),
		IssuedAtMS: uint64(evaluatedAtMS), TTLMS: request.TTLMS,
	}, candidates)
	if err != nil {
		schedulerSelectionLeaseError(w, r, err)
		return
	}
	writeSchedulerSelectionLeaseResponse(w, r, owner, claim, replayed, "scheduler lease response is invalid")
}

func (handler schedulerSelectionLeaseRenewalHandler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !validSchedulerSelectionLeaseEndpoint(w, r, schedulerSelectionLeaseRenewalPath, "scheduler lease renewal") {
		return
	}
	idempotencyKey, err := requestIdempotencyKey(r)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	var request schedulerSelectionLeaseRenewalRequest
	body, err := readStrictConversationJSON(w, r, &request)
	if err != nil {
		writeConversationRequestError(w, r, err)
		return
	}
	if !hasExactRequiredFields(
		body,
		"conversation_id", "run_id", "attempt_id", "target_id", "epoch", "fencing_token", "ttl_ms",
	) || request.TTLMS == 0 {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_request", "scheduler lease renewal request is invalid")
		return
	}
	owner, ok := authenticatedSessionOwner(r)
	if !ok {
		writeConversationError(w, r, http.StatusUnauthorized, "invalid_token", "authentication is required")
		return
	}
	// Renewal extends a device reservation, so it must still be tied to a
	// durable owner-scoped Run. A nil backend remains valid for value-only
	// route tests; the production EXECUTE assembly supplies the Runtime
	// backend. Release deliberately has no such read so deleting a Run cannot
	// strand the cleanup path for an already-issued lease.
	if err := verifyOwnedRunReference(r.Context(), handler.backend, owner, request.ConversationID, request.RunID); err != nil {
		writeOwnedRunReferenceError(w, r, err)
		return
	}
	handler.renewLease(w, r, owner, request, idempotencyKey)
}

func (handler schedulerSelectionLeaseRenewalHandler) renewLease(
	w http.ResponseWriter, r *http.Request, owner sessionOwner, request schedulerSelectionLeaseRenewalRequest, idempotencyKey string,
) {
	evaluatedAtMS, err := handler.now(r.Context())
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	if evaluatedAtMS <= 0 || evaluatedAtMS > deviceplacement.MaxSafeIntegerMS {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease renewal clock response is invalid")
		return
	}
	canonicalRequest, err := json.Marshal(request)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", "scheduler lease renewal request cannot be canonicalized")
		return
	}
	digest := sha256.Sum256(canonicalRequest)
	registry, err := inventoryleasefiles.NewPersistedExecutionLeaseRegistryFileSetWriteAdapter(
		handler.registryPath,
		deviceidentity.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
	)
	if err != nil {
		writeConversationBackendError(w, r, err)
		return
	}
	entry, replayed, err := registry.Renew(r.Context(), executionleaseregistry.RenewRequest{
		ConversationID: request.ConversationID, RunID: request.RunID, AttemptID: request.AttemptID,
		Proof: executionlease.LeaseProof{
			AttemptID: request.AttemptID, TargetID: request.TargetID,
			Epoch: request.Epoch, FencingToken: request.FencingToken,
		},
		IdempotencyKey: idempotencyKey, RequestSHA256: hex.EncodeToString(digest[:]),
		IssuedAtMS: uint64(evaluatedAtMS), TTLMS: request.TTLMS,
	})
	if err != nil {
		schedulerSelectionLeaseError(w, r, err)
		return
	}
	writeSchedulerSelectionLeaseResponse(w, r, owner, entry, replayed, "scheduler lease renewal response is invalid")
}

func writeSchedulerSelectionLeaseResponse(
	w http.ResponseWriter, r *http.Request, owner sessionOwner, entry executionleaseregistry.RegistryEntry, replayed bool, invalidMessage string,
) {
	response := schedulerSelectionLeaseResponse{
		SchemaVersion: executionleaseregistry.RegistrySchemaVersion, EvaluationMode: executionleaseregistry.RegistryEvaluationMode,
		Owner:          owner.placementOwner(),
		ConversationID: entry.ConversationID, RunID: entry.RunID, AttemptID: entry.AttemptID,
		DeviceID: entry.DeviceID, InstanceID: entry.InstanceID,
		InventoryRevision: entry.Revision, Generation: entry.Generation,
		HeartbeatSequence: entry.HeartbeatSequence, Grant: entry.Grant, Replayed: replayed,
		Authority: schedulerSelectionLeaseAuthority{PlacementSelected: true, ReservationCreated: true, LeaseIssued: true},
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		writeConversationError(w, r, http.StatusBadGateway, "device_placement_invalid", invalidMessage)
		return
	}
	writeJSON(w, r, http.StatusOK, append(encoded, '\n'))
}

func validSchedulerSelectionLeaseEndpoint(w http.ResponseWriter, r *http.Request, path, operation string) bool {
	if r.URL.EscapedPath() != path {
		writeConversationError(w, r, http.StatusNotFound, "not_found", "route not found")
		return false
	}
	if r.URL.ForceQuery || r.URL.RawQuery != "" {
		writeConversationError(w, r, http.StatusBadRequest, "invalid_query", operation+" does not accept query parameters")
		return false
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeConversationError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return false
	}
	return true
}
