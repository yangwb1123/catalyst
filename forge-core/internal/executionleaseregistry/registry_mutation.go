// Mutating registry steps: the pieces Claim, Renew, and Release delegate to.
// Every helper here is a pure function of the caller-held registry image; it
// reads no storage and no clock. The durable image contract stays in
// registry.go and each step keeps its own name here.

package executionleaseregistry

import (
	"forgeos/forge-core/internal/executionlease"
	"math"
	"sort"
	"strings"
)

// requireFencingToken rejects a blank or malformed fencing token without
// echoing it back to the caller.
func requireFencingToken(fencingToken string) error {
	if strings.TrimSpace(fencingToken) == "" {
		return ErrTokenRequired
	}
	return validateToken(fencingToken)
}

// claimCandidates validates the inventory observation and returns it in the
// deterministic device/instance order that decides the eligible target.
func claimCandidates(candidates []ClaimCandidate) ([]ClaimCandidate, error) {
	if len(candidates) == 0 {
		return nil, ErrNoEligibleTarget
	}
	for _, candidate := range candidates {
		if !validCandidate(candidate) {
			return nil, ErrInvalidClaimRequest
		}
	}
	sorted := append([]ClaimCandidate(nil), candidates...)
	sort.Slice(sorted, func(left, right int) bool {
		if sorted[left].DeviceID == sorted[right].DeviceID {
			return sorted[left].InstanceID < sorted[right].InstanceID
		}
		return sorted[left].DeviceID < sorted[right].DeviceID
	})
	for index := 1; index < len(sorted); index++ {
		if sorted[index-1].DeviceID == sorted[index].DeviceID && sorted[index-1].InstanceID == sorted[index].InstanceID {
			return nil, ErrInvalidClaimRequest
		}
	}
	return sorted, nil
}

// claimTarget walks the ordered candidates and returns the first target no
// active entry reserves, appended to the caller-held image in canonical order.
func claimTarget(
	entries []RegistryEntry,
	request ClaimRequest,
	candidates []ClaimCandidate,
	fencingToken string,
) ([]RegistryEntry, RegistryEntry, bool, error) {
	for _, candidate := range candidates {
		claimed, occupied, err := claimCandidate(entries, request, candidate, fencingToken)
		if err != nil {
			return nil, RegistryEntry{}, false, err
		}
		if occupied {
			continue
		}
		if len(entries) >= maxRegistryEntries {
			return nil, RegistryEntry{}, false, ErrInvalidRegistry
		}
		replacement := cloneEntries(entries)
		replacement = append(replacement, claimed)
		sortEntries(replacement)
		return replacement, claimed, false, nil
	}
	return nil, RegistryEntry{}, false, ErrTargetReserved
}

// claimCandidate issues the next fencing epoch for one inventory candidate
// unless an active entry still reserves its target.
func claimCandidate(
	entries []RegistryEntry,
	request ClaimRequest,
	candidate ClaimCandidate,
	fencingToken string,
) (RegistryEntry, bool, error) {
	nextEpoch, occupied, err := nextTargetEpoch(entries, candidate.InstanceID, request.IssuedAtMS)
	if err != nil || occupied {
		return RegistryEntry{}, occupied, err
	}
	grant, issueErr := executionlease.Issue(request.AttemptID, candidate.InstanceID, nextEpoch, fencingToken, request.IssuedAtMS, request.TTLMS)
	if issueErr != nil {
		return RegistryEntry{}, false, issueErr
	}
	claimed := RegistryEntry{
		ConversationID: request.ConversationID, RunID: request.RunID,
		AttemptID: request.AttemptID, IdempotencyKey: request.IdempotencyKey,
		RequestSHA256: request.RequestSHA256, DeviceID: candidate.DeviceID,
		InstanceID: candidate.InstanceID, Revision: candidate.Revision,
		Generation: candidate.Generation, HeartbeatSequence: candidate.HeartbeatSequence,
		Grant: grant,
	}
	if err := claimed.Validate(); err != nil {
		return RegistryEntry{}, false, err
	}
	return claimed, false, nil
}

// nextTargetEpoch reports the epoch a fresh claim must use for one target and
// whether a durable entry still reserves it at the observed time.
func nextTargetEpoch(entries []RegistryEntry, targetID string, observedAtMS uint64) (uint64, bool, error) {
	nextEpoch := uint64(1)
	occupied := false
	for _, prior := range entries {
		if prior.InstanceID != targetID {
			continue
		}
		if prior.Grant.Epoch == math.MaxUint64 {
			return 0, false, ErrInvalidRegistry
		}
		if prior.Grant.Epoch >= nextEpoch {
			nextEpoch = prior.Grant.Epoch + 1
		}
		if prior.IsActive(observedAtMS) {
			occupied = true
		}
	}
	return nextEpoch, occupied, nil
}

// fencedHolder locates the entry an exact fenced proof identifies, its position
// in the image, and the newest epoch observed for that target. A proof matching
// no entry is ErrLeaseNotFound, never a stale-epoch result.
func fencedHolder(
	entries []RegistryEntry,
	conversationID string,
	runID string,
	attemptID string,
	proof executionlease.LeaseProof,
) (RegistryEntry, int, uint64, error) {
	holder := RegistryEntry{}
	holderIndex := -1
	highestEpoch := uint64(0)
	for index, prior := range entries {
		if err := prior.Validate(); err != nil {
			return RegistryEntry{}, 0, 0, err
		}
		if prior.InstanceID == proof.TargetID && prior.Grant.Epoch > highestEpoch {
			highestEpoch = prior.Grant.Epoch
		}
		if prior.ConversationID == conversationID && prior.RunID == runID &&
			prior.AttemptID == attemptID && prior.Grant.Proof() == proof {
			holder = prior
			holderIndex = index
		}
	}
	if holderIndex < 0 {
		return RegistryEntry{}, 0, 0, ErrLeaseNotFound
	}
	return holder, holderIndex, highestEpoch, nil
}

// renewableHolder returns the entry a renew proof may re-issue: the current,
// unreleased, still-active incarnation of its target.
func renewableHolder(entries []RegistryEntry, request RenewRequest) (RegistryEntry, error) {
	current, _, highestEpoch, err := fencedHolder(
		entries, request.ConversationID, request.RunID, request.AttemptID, request.Proof)
	if err != nil {
		return RegistryEntry{}, err
	}
	if highestEpoch > request.Proof.Epoch {
		return RegistryEntry{}, ErrLeaseStale
	}
	if current.ReleasedAtMS != 0 {
		return RegistryEntry{}, ErrLeaseReleased
	}
	if !current.Grant.IsActive(request.IssuedAtMS) {
		return RegistryEntry{}, executionlease.ErrLeaseExpired
	}
	return current, nil
}

// renewedEntry re-issues the current lease under a replacement fencing token and
// binds the replacement grant to the caller-held claim and observation.
func renewedEntry(current RegistryEntry, request RenewRequest, fencingToken string) (RegistryEntry, error) {
	if err := requireFencingToken(fencingToken); err != nil {
		return RegistryEntry{}, err
	}
	grant, err := current.Grant.Renew(request.IssuedAtMS, fencingToken, request.TTLMS)
	if err != nil {
		return RegistryEntry{}, err
	}
	renewed := RegistryEntry{
		ConversationID: request.ConversationID, RunID: request.RunID,
		AttemptID: request.AttemptID, IdempotencyKey: request.IdempotencyKey,
		RequestSHA256: request.RequestSHA256, DeviceID: current.DeviceID,
		InstanceID: current.InstanceID, Revision: current.Revision,
		Generation: current.Generation, HeartbeatSequence: current.HeartbeatSequence,
		Grant: grant,
	}
	if err := renewed.Validate(); err != nil {
		return RegistryEntry{}, err
	}
	return renewed, nil
}

// releasableHolder returns the entry a release proof may mark inactive and its
// position in the image. Releasing only clears activity; the epoch and token
// stay in history so a stale Runner proof is still fenced.
func releasableHolder(entries []RegistryEntry, request ReleaseRequest) (RegistryEntry, int, error) {
	current, index, highestEpoch, err := fencedHolder(
		entries, request.ConversationID, request.RunID, request.AttemptID, request.Proof)
	if err != nil {
		return RegistryEntry{}, 0, err
	}
	if highestEpoch > request.Proof.Epoch {
		return RegistryEntry{}, 0, ErrLeaseStale
	}
	if current.ReleasedAtMS != 0 {
		return RegistryEntry{}, 0, ErrLeaseReleased
	}
	if !current.Grant.IsActive(request.ReleasedAtMS) {
		return RegistryEntry{}, 0, executionlease.ErrLeaseExpired
	}
	released := current
	released.ReleaseIdempotencyKey = request.IdempotencyKey
	released.ReleaseRequestSHA256 = request.RequestSHA256
	released.ReleasedAtMS = request.ReleasedAtMS
	if err := released.Validate(); err != nil {
		return RegistryEntry{}, 0, err
	}
	return released, index, nil
}
