//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestReadAcceptedDecisionRejectsNonreplayedTransition(t *testing.T) {
	fixture := newAuthorityFixture(t)
	selector := DecisionHeadSelector{"ADR-9155", storageHeadScope}
	storageHeadProposal(t, fixture, selector.ADRID, "PostgreSQL", nil)
	_, input := acceptFirstStorageHead(t, fixture)
	distinct := loadRawObject(t, input.RequestJSON)
	distinct["idempotency_key"] = "unmatched-valid-historical-request"
	resealLifecycleRequest(t, distinct, fixture.lifecycleRequestPrivate)
	input.RequestJSON = canonicalForTest(t, distinct)
	got, err := ReadAcceptedDecision(fixture.lifecycleConfig, input, fixture.lifecycleTrust(), selector)
	assertLifecycleCode(t, err, codeInputRejected)
	if got.ADRID != "" || got.Context != "" {
		t.Fatal("no exact historical replay returned selected head")
	}
}

func TestDecisionSnapshotRequiresSealedHistoricalReplay(t *testing.T) {
	fixture := newAuthorityFixture(t)
	storageHeadProposal(t, fixture, "ADR-9155", "PostgreSQL", nil)
	stored, _ := acceptFirstStorageHead(t, fixture)
	for _, value := range []*StoredTransition{nil, {}, stored} {
		snapshot, err := observedDecisionSnapshot(value)
		assertLifecycleCode(t, err, codeStateRejected)
		if snapshot != nil {
			t.Fatal("non-replay result supplied an authenticated snapshot")
		}
	}
}

// The public reader only receives authenticated snapshots. A deliberately
// incoherent detached copy verifies the join also rejects local binding drift.
func TestProjectAcceptedDecisionRejectsBrokenAdmissionClosure(t *testing.T) {
	fixture := newAuthorityFixture(t)
	selector := DecisionHeadSelector{"ADR-9156", storageHeadScope}
	storageHeadProposal(t, fixture, selector.ADRID, "PostgreSQL", nil)
	_, input := acceptFirstStorageHead(t, fixture)
	trust := fixture.lifecycleTrust()
	observed, err := readDecisionState(fixture.lifecycleConfig, input, trust, selector)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range brokenHeadAdmissionFixtures() {
		t.Run(item.name, func(t *testing.T) {
			state := *observed
			state.view, state.ledger = cloneObject(observed.view), cloneObject(observed.ledger)
			row := state.view["decisions"].([]any)[0].(map[string]any)
			entry := state.ledger["entries"].([]any)[0].(map[string]any)
			item.drift(row, entry)
			got, err := projectAcceptedDecision(&state, selector, trust.ObservedAtUnixMS)
			assertLifecycleCode(t, err, codeStateRejected)
			if got.ADRID != "" || got.Alternatives != nil {
				t.Fatal("broken Accepted head closure returned source")
			}
		})
	}
}

type brokenHeadAdmissionFixture struct {
	name  string
	drift func(row, entry map[string]any)
}

func brokenHeadAdmissionFixtures() []brokenHeadAdmissionFixture {
	return []brokenHeadAdmissionFixture{
		{"not Accepted", func(row, _ map[string]any) { row["status"] = "superseded" }},
		{"acceptance ID mismatch", func(row, _ map[string]any) { row["acceptance_id"] = "different-id" }},
		{"acceptance digest mismatch", func(row, _ map[string]any) { row["acceptance_sha256"] = "different-digest" }},
		{"immutable document name mismatch", func(row, _ map[string]any) { row["document_name"] = "ADR-9156-wrong.md" }},
		{"request digest mismatch", func(_, entry map[string]any) {
			entry["request"].(map[string]any)["request_sha256"] = "different-request"
		}},
		{"Body mismatch", func(_, entry map[string]any) {
			request := entry["request"].(map[string]any)
			prerequisite := request["acceptance_prerequisite"].(map[string]any)
			prerequisite["proposal_binding"].(map[string]any)["body_sha256"] = "different-body"
		}},
		{"exact-size source bytes drifted", func(_, entry map[string]any) {
			request := entry["request"].(map[string]any)
			key := "proposal_document_base64url"
			raw, _ := base64.RawURLEncoding.DecodeString(request[key].(string))
			raw = bytes.Replace(raw, []byte("Select PostgreSQL."), []byte("Select postgresql."), 1)
			request[key] = base64.RawURLEncoding.EncodeToString(raw)
		}},
	}
}
