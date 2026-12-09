//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	approval "forgeos/forge-core/internal/authenticatedadrapprovalauthority"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
	"forgeos/forge-core/internal/contextpackagecontract"
	bridge "forgeos/forge-core/internal/reflectionadrobservation"
	"forgeos/forge-core/internal/reflectioncase"
)

type reflectionTokenCounter struct{}

func (reflectionTokenCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{
		TokenizerID:     "forgeos.token-counter.utf8-bytes/v1",
		TokenizerSHA256: "44799f99769528ecb46bcad483faf2d8ff4ab086bf32b2fe692a18f0eebea3cf",
	}
}

func (reflectionTokenCounter) Count(value []byte) (uint64, error) { return uint64(len(value)), nil }

func reflectionProofContext(t *testing.T) (reflectioncase.Binding, []byte, []byte) {
	t.Helper()
	var golden struct {
		Request contextpackagecontract.BuildRequest `json:"request"`
	}
	raw := readTestFile(t, filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "context-package-v1.json"))
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	pkg, err := contextpackagecontract.Assemble(&golden.Request, reflectionTokenCounter{})
	if err != nil {
		t.Fatal(err)
	}
	pkgBytes, err := contextpackagecontract.CanonicalPackageJSON(pkg)
	if err != nil {
		t.Fatal(err)
	}
	reqBytes, err := contextpackagecontract.CanonicalRequestJSON(&golden.Request)
	if err != nil {
		t.Fatal(err)
	}
	task, source := pkg.TaskBinding, pkg.SourceBinding
	return reflectioncase.Binding{
		ArtifactSHA256: strings.Repeat("a", 64), ContextSHA256: pkg.ContextSHA256,
		ProjectID: task.ProjectID, ChangeID: task.ChangeID, RunID: task.RunID, TaskID: task.TaskID,
		AsOfUnixMS: source.AsOfUnixMS, PolicySHA256: source.PolicySHA256,
		SourceRevision: source.SourceRevision, SourceTreeSHA256: source.SourceTreeSHA256,
	}, reqBytes, pkgBytes
}

func reflectionProof(t *testing.T, caseID, destination string) bridge.Reflection {
	t.Helper()
	binding, contextReq, pkg := reflectionProofContext(t)
	c := reflectioncase.Case{
		APIVersion: reflectioncase.CaseAPI, Canonicalization: reflectioncase.Canonicalization, CaseID: caseID,
		Assumptions: []reflectioncase.AssumptionRequirement{}, Binding: binding,
		RequiredVerifications: []reflectioncase.VerificationRequirement{
			{CheckID: "integration", CommandSHA256: strings.Repeat("b", 64), EvidenceType: "test_run"},
		},
	}
	caseBytes, err := reflectioncase.CanonicalCaseJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	input := reflectioncase.FirstPassInput{CaseJSON: caseBytes, ContextRequestJSON: contextReq,
		ContextPackageJSON: pkg, RecordsJSON: []byte("[]")}
	lock, err := reflectioncase.LockFirstPass(input)
	if err != nil {
		t.Fatal(err)
	}
	routing, err := reflectioncase.CanonicalRoutingRequestJSON(reflectionProofRoute(t, lock, destination))
	if err != nil {
		t.Fatal(err)
	}
	report, err := reflectioncase.BuildReport(input, lock, routing, nil)
	if err != nil {
		t.Fatal(err)
	}
	receipt := loadRawObject(t, report)["routing_receipts"].([]any)[0].(map[string]any)
	return bridge.Reflection{FirstPass: input, LockedJSON: lock, RoutingJSON: routing,
		ReportJSON: report, ReceiptSHA256: receipt["receipt_sha256"].(string)}
}

func reflectionProofRoute(t *testing.T, lock []byte, destination string) reflectioncase.RoutingRequest {
	t.Helper()
	node := loadRawObject(t, lock)
	findings := node["findings"].([]any)
	if len(findings) != 1 || findings[0].(map[string]any)["required"] != true {
		t.Fatal("expected exactly one genuinely required verification finding")
	}
	return reflectioncase.RoutingRequest{
		APIVersion: reflectioncase.RouteAPI, Canonicalization: reflectioncase.Canonicalization,
		FirstPassSHA256: node["first_pass_sha256"].(string),
		Routes: []reflectioncase.RoutingChoice{{Destination: destination,
			FindingID: findings[0].(map[string]any)["finding_id"].(string), OwnerRef: "declared-reflection-reviewer"}},
	}
}

func reflectionRouteKey(t *testing.T, proof bridge.Reflection) string {
	t.Helper()
	got, err := bridge.DeriveAcceptanceKey(proof)
	if err != nil {
		t.Fatal(err)
	}
	receiptBytes, err := hex.DecodeString(proof.ReceiptSHA256)
	if err != nil {
		t.Fatal(err)
	}
	want := "reflection-adr-v1:" +
		domainDigest("forgeos.governance.reflection-adr-idempotency.v1\x00", receiptBytes)
	if got != want || len(got) != 82 {
		t.Fatalf("receipt-only native key differs: %s", got)
	}
	return got
}

func reflectionSignedRequest(t *testing.T, fixture *authorityFixture, id, routeKey string,
	sequence int64, prior *StoredTransition, supersedes ...string) (*approval.StoredAuthorization, EncodedTransitionInput) {
	t.Helper()
	storageHeadProposal(t, fixture, id, "PostgreSQL", supersedes)
	var (
		authorization *approval.StoredAuthorization
		ledger        any
		head          = domainDigest(headDomain, []byte("[]"))
		targets       = []any{}
	)
	if prior == nil {
		authorization = fixture.approvalStored(t)
	} else {
		authorization = fixture.approvalStoredIn(t, fmt.Sprintf("approval-state-reflection-%d", sequence))
		var rows []any
		ledger, head, rows = statePosition(t, prior.StateJSON())
		targets = targetRefs(rows, supersedes...)
	}
	request := fixture.lifecycleInputAt(t, authorization, sequence, ledger, head, targets)
	node := loadRawObject(t, request.RequestJSON)
	node["idempotency_key"] = routeKey
	resealLifecycleRequest(t, node, fixture.lifecycleRequestPrivate)
	return authorization, EncodedTransitionInput{RequestJSON: canonicalForTest(t, node)}
}

func storeReflectionAcceptance(t *testing.T, fixture *authorityFixture, id, key string,
	sequence int64, prior *StoredTransition, supersedes ...string) (*StoredTransition, EncodedTransitionInput) {
	t.Helper()
	authorization, request := reflectionSignedRequest(t, fixture, id, key, sequence, prior, supersedes...)
	stored, err := lifecycle.TransitionAndStore(fixture.lifecycleConfig, request, authorization, fixture.lifecycleTrust())
	if err != nil {
		t.Fatal(err)
	}
	return stored, request
}

func reflectionObservationInput(fixture *authorityFixture, r0 bridge.Reflection, request EncodedTransitionInput) bridge.Input {
	return bridge.Input{Reflection: r0, Config: fixture.lifecycleConfig, Request: request, Trust: fixture.lifecycleTrust()}
}

func TestReflectionADRReallyReplaysOneUnappliedRequiredRoute(t *testing.T) {
	proof := reflectionProof(t, "native-adr-follow-up", "adr")
	key := reflectionRouteKey(t, proof)
	changed := proof
	changed.Rationale = []byte("unverified non-evidentiary context only")
	revised, err := reflectioncase.BuildReport(changed.FirstPass, changed.LockedJSON, changed.RoutingJSON, changed.Rationale)
	if err != nil {
		t.Fatal(err)
	}
	changed.ReportJSON = revised
	if bytes.Equal(proof.ReportJSON, revised) || reflectionRouteKey(t, changed) != key {
		t.Fatal("key must bind only the exact receipt, not other report fields")
	}
	for _, destination := range []string{"claim", "debt", "eval", "rule", "new_work_intent"} {
		t.Run(destination, func(t *testing.T) {
			notADR := reflectionProof(t, "other-follow-up", destination)
			if obtained, err := bridge.DeriveAcceptanceKey(notADR); err == nil || obtained != "" {
				t.Fatal("another destination acquired an ADR key")
			}
		})
	}
}

func TestReflectionADRCitesOriginalAcceptanceEvenAfterNativeSupersession(t *testing.T) {
	proof := reflectionProof(t, "initial-adr-follow-up", "adr")
	fixture := newAuthorityFixture(t)
	key := reflectionRouteKey(t, proof)
	stored, signed := storeReflectionAcceptance(t, fixture, "ADR-9251", key, 1, nil)
	later := reflectionProof(t, "other-adr-follow-up", "adr")
	head, supersession := storeReflectionAcceptance(t, fixture, "ADR-9252", reflectionRouteKey(t, later), 2, stored, "ADR-9251")
	// The isolated writer needed these temporary seeds. Neither is available
	// to the historical reader and neither is part of the requested evidence.
	for _, seed := range []string{fixture.lifecycleConfig.StateSignerSeedPath, fixture.approvalConfig.StateSignerSeedPath} {
		if err := os.Remove(filepath.Join(fixture.lifecycleConfig.AuthorityRoot, seed)); err != nil {
			t.Fatal(err)
		}
	}
	before := directorySnapshot(t, lifecycleStateDir(fixture))
	got, err := bridge.Observe(reflectionObservationInput(fixture, proof, signed))
	if err != nil {
		t.Fatal(err)
	}
	assertReflectionCitation(t, got, head.StateJSON(), signed, proof, key)
	rejectReflectionObservation(t, reflectionObservationInput(fixture, later, supersession))
	assertDirectoryUnchanged(t, lifecycleStateDir(fixture), before)
	snapshot := readTestFile(t, filepath.Join(lifecycleStateDir(fixture), stateFile))
	if !bytes.Equal(snapshot, head.StateJSON()) {
		t.Fatal("historical citation modified durable state")
	}
}

func assertReflectionCitation(t *testing.T, raw, stateRaw []byte, signed EncodedTransitionInput, proof bridge.Reflection, key string) {
	t.Helper()
	output, state, request := loadRawObject(t, raw), loadRawObject(t, stateRaw), loadRawObject(t, signed.RequestJSON)
	ledger := state["ledger"].(map[string]any)
	entry := ledger["entries"].([]any)[0].(map[string]any)
	receipt := entry["acceptance_receipt"].(map[string]any)
	expect := map[string]any{
		"api_version": bridge.ObservationAPI, "acceptance_id": receipt["acceptance_id"],
		"acceptance_sha256": receipt["acceptance_sha256"], "adr_id": "ADR-9251",
		"signed_request_sha256": request["request_sha256"], "lifecycle_sequence": int64(1),
		"lifecycle_entry_sha256": entry["entry_sha256"], "lifecycle_ledger_sha256": ledger["ledger_sha256"],
		"lifecycle_state_sha256": state["state_sha256"], "proposal_binding_sha256": receipt["proposal_binding_sha256"],
		"authorization": "none", "lifecycle_effect": "none", "route_applied": false,
		"route_disposition": "proposal_only_not_submitted", "route_idempotency_key": key,
		"route_receipt_sha256": proof.ReceiptSHA256, "evidence": "historical_native_acceptance_citation_only",
		"reflection_report_sha256": loadRawObject(t, proof.ReportJSON)["report_sha256"],
	}
	for field, want := range expect {
		if output[field] != want {
			t.Fatalf("%s: got %#v, want %#v", field, output[field], want)
		}
	}
	seal := output["observation_sha256"]
	output["observation_sha256"] = ""
	if len(output) != len(expect)+2 || seal != domainDigest("forgeos.governance.reflection-adr-historical-observation.v1\x00", canonicalForTest(t, output)) {
		t.Fatal("citation added unexpected claims or changed sealed content")
	}
}

func TestReflectionADRRejectsDetachedR0OrNativeRequestAndTrust(t *testing.T) {
	proof := reflectionProof(t, "history-replay-adversary", "adr")
	fixture := newAuthorityFixture(t)
	stored, signed := storeReflectionAcceptance(t, fixture, "ADR-9253", reflectionRouteKey(t, proof), 1, nil)
	base := reflectionObservationInput(fixture, proof, signed)
	for _, testCase := range []struct {
		name string
		edit func(*bridge.Input)
	}{
		{"foreign selector", func(in *bridge.Input) { in.Reflection.ReceiptSHA256 = strings.Repeat("d", 64) }},
		{"applied report", func(in *bridge.Input) {
			in.Reflection.ReportJSON = bytes.Replace(in.Reflection.ReportJSON, []byte(`"applied":false`), []byte(`"applied":true`), 1)
		}},
		{"alter locked closure", func(in *bridge.Input) { in.Reflection.LockedJSON = append(bytes.Clone(in.Reflection.LockedJSON), '\n') }},
		{"mismatched rationale", func(in *bridge.Input) { in.Reflection.Rationale = []byte("new rationale without report replay") }},
		{"unrelated route", func(in *bridge.Input) { in.Reflection = reflectionProof(t, "nonmatching-follow-up", "adr") }},
		{"noncanonical native input", func(in *bridge.Input) { in.Request.RequestJSON = append(bytes.Clone(in.Request.RequestJSON), '\n') }},
		{"wrong pinned root", func(in *bridge.Input) { in.Trust.PinnedLifecycleTrustRootSHA256 = strings.Repeat("e", 64) }},
		{"wrong signature", func(in *bridge.Input) {
			node := loadRawObject(t, in.Request.RequestJSON)
			node["signature"].(map[string]any)["signature_base64url"] = strings.Repeat("A", 86)
			in.Request.RequestJSON = canonicalForTest(t, node)
		}},
		{"wrong signed payload with same route key", func(in *bridge.Input) {
			node := loadRawObject(t, in.Request.RequestJSON)
			node["expires_at_unix_ms"] = testObserved + 199_990
			resealLifecycleRequest(t, node, fixture.lifecycleRequestPrivate)
			in.Request.RequestJSON = canonicalForTest(t, node)
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := base
			testCase.edit(&candidate)
			rejectReflectionObservation(t, candidate)
		})
	}
	if snapshot := readTestFile(t, filepath.Join(lifecycleStateDir(fixture), stateFile)); !bytes.Equal(snapshot, stored.StateJSON()) {
		t.Fatal("failing observation changed native state")
	}
}

func TestReflectionADRRejectsUnrelatedOnlyAndUnstoredMatchingRequest(t *testing.T) {
	proof := reflectionProof(t, "no-persisted-correlated-acceptance", "adr")
	fixture := newAuthorityFixture(t)
	key := reflectionRouteKey(t, proof)
	unrelated, native := storeReflectionAcceptance(t, fixture, "ADR-9254", "independent-native-acceptance", 1, nil)
	if _, err := lifecycle.ReplayStored(fixture.lifecycleConfig, native, fixture.lifecycleTrust()); err != nil {
		t.Fatal("unrelated native acceptance is not a valid negative control")
	}
	rejectReflectionObservation(t, reflectionObservationInput(fixture, proof, native))
	_, signed := reflectionSignedRequest(t, fixture, "ADR-9255", key, 2, unrelated)
	rejectReflectionObservation(t, reflectionObservationInput(fixture, proof, signed))
	if snapshot := readTestFile(t, filepath.Join(lifecycleStateDir(fixture), stateFile)); !bytes.Equal(snapshot, unrelated.StateJSON()) {
		t.Fatal("observer created or replaced a native acceptance")
	}
}

func rejectReflectionObservation(t *testing.T, input bridge.Input) {
	t.Helper()
	if got, err := bridge.Observe(input); err == nil || got != nil {
		t.Fatalf("detached or unsupported observation produced a citation: %s / %v", got, err)
	}
}
