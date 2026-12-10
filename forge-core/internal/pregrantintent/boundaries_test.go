package pregrantintent

import (
	"bytes"
	"strings"
	"testing"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func rejectBuild(t *testing.T, in Inputs, why string) {
	t.Helper()
	if out, err := Build(in); err == nil || out != nil || (why != "" && !strings.Contains(err.Error(), why)) {
		t.Fatalf("want closed failure containing %q, got %s / %v", why, out, err)
	}
}

func TestRefusesNonexactOrOversizedPreimages(t *testing.T) {
	testCases := []struct {
		name string
		edit func(*Inputs)
	}{
		{"missing proposal", func(in *Inputs) { in.DecisionTransactionJSON = nil }},
		{"altered proposal canonical form", func(in *Inputs) { in.DecisionTransactionJSON = append(in.DecisionTransactionJSON, '\n') }},
		{"oversized proposal", func(in *Inputs) { in.DecisionTransactionJSON = make([]byte, maxTransaction+1) }},
		{"oversized action", func(in *Inputs) { in.RequestedActionJSON = make([]byte, maxAction+1) }},
		{"oversized receipt", func(in *Inputs) { in.ReadArtifactReceiptJSON = make([]byte, maxReceipt+1) }},
		{"missing receipt", func(in *Inputs) { in.ReadArtifactReceiptJSON = nil }},
		{"altered action whitespace", func(in *Inputs) { in.RequestedActionJSON = append(in.RequestedActionJSON, ' ') }},
		{"altered receipt digest", func(in *Inputs) {
			in.ReadArtifactReceiptJSON = bytes.Replace(in.ReadArtifactReceiptJSON,
				[]byte(strings.Repeat("a", 64)), []byte(strings.Repeat("b", 64)), 1)
		}},
		{"payload whitespace", func(in *Inputs) { in.PlanPayloadJSON = append(in.PlanPayloadJSON, '\n') }},
		{"duplicate key with same value", func(in *Inputs) {
			in.PlanPayloadJSON = bytes.Replace(in.PlanPayloadJSON, []byte(`"mode":"repo_read_only"`),
				[]byte(`"mode":"repo_read_only","mode":"repo_read_only"`), 1)
		}},
		{"unknown post-Grant key", func(in *Inputs) {
			in.PlanPayloadJSON = append(in.PlanPayloadJSON[:len(in.PlanPayloadJSON)-1], []byte(`,"grant_sha256":null}`)...)
		}},
		{"null read", func(in *Inputs) { in.PlanPayloadJSON = []byte("null") }},
		{"oversized payload", func(in *Inputs) { in.PlanPayloadJSON = make([]byte, maxPayload+1) }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			in := makeFixture(t).encode(t)
			tc.edit(&in)
			rejectBuild(t, in, "")
		})
	}
}

func TestCanonicalPlanRequiresOneBoundedReadAndExplicitNoWrites(t *testing.T) {
	testCases := []struct {
		name string
		edit func(*PlanPayload)
	}{
		{"missing CAS", func(p *PlanPayload) { p.CAS = CASDeclaration{} }},
		{"omitted CAS array", func(p *PlanPayload) { p.CAS.Preconditions = nil }},
		{"active CAS", func(p *PlanPayload) { p.CAS.Preconditions = []string{"forbidden-cas"} }},
		{"omitted write set", func(p *PlanPayload) { p.Writes = nil }},
		{"write declared", func(p *PlanPayload) { p.Writes = []string{"docs/README.md"} }},
		{"zero reads", func(p *PlanPayload) { p.Reads = []ReadExpectation{} }},
		{"two reads", func(p *PlanPayload) { p.Reads = append(p.Reads, p.Reads[0]) }},
		{"protected path", func(p *PlanPayload) { p.Reads[0].Path = "docs/.GiT/index" }},
		{"path alias", func(p *PlanPayload) { p.Reads[0].Path = "docs/../README.md" }},
		{"unsafe path", func(p *PlanPayload) { p.Reads[0].Path = "docs/*.md" }},
		{"absolute path", func(p *PlanPayload) { p.Reads[0].Path = "/docs/README.md" }},
		{"excess bytes", func(p *PlanPayload) { p.Reads[0].ContentBytes = maxReadBytes + 1 }},
		{"noncanonical digest", func(p *PlanPayload) { p.Reads[0].ContentSHA256 = strings.Repeat("A", 64) }},
		{"non-native receipt identity", func(p *PlanPayload) { p.Reads[0].Receipt.ArtifactReceiptID = "artifact-receipt-unbound" }},
		{"zero world", func(p *PlanPayload) { p.ExpectedWorldVersion = 0 }},
		{"excess world", func(p *PlanPayload) { p.ExpectedWorldVersion = maxExpectedVersion + 1 }},
		{"zero resource", func(p *PlanPayload) { p.Reads[0].ExpectedResourceVersion = 0 }},
		{"missing version source", func(p *PlanPayload) { p.VersionSourceRef = "" }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			p := makeFixture(t).plan
			tc.edit(&p)
			if out, err := CanonicalPlanPayloadJSON(p); err == nil || out != nil {
				t.Fatal("invalid plan supplied a canonical baseline")
			}
		})
	}
	if _, err := PlanPayloadSHA256([]byte("{}")); err == nil {
		t.Fatal("invalid plan returned an independent digest")
	}
}

func TestStandalonePlanDigestRejectsAnUnboundReceiptID(t *testing.T) {
	plan := makeFixture(t).plan
	plan.Reads[0].Receipt.ArtifactReceiptSHA256 = strings.Repeat("a", 64)
	raw, err := encode(plan, maxPayload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PlanPayloadSHA256(raw); err == nil {
		t.Fatal("sealed a plan with a receipt ID that does not bind its digest")
	}
}

func TestActionMustBeNativeSelectedExactLocalReadAndBounded(t *testing.T) {
	testCases := []struct {
		name   string
		edit   func(map[string]any)
		rebind bool
		why    string
	}{
		{"other selected action", func(m map[string]any) { m["usage"].(map[string]any)["output_bytes"] = int64(101) }, false, "selected native option"},
		{"write", func(m map[string]any) { m["effect_id"] = "repo.write" }, true, "one exact repo.read"},
		{"other exact path", func(m map[string]any) { m["resources"] = readAction("docs/OTHER.md")["resources"] }, true, "exact planned repository path"},
		{"network", func(m map[string]any) { m["usage"].(map[string]any)["network_bytes"] = int64(1) }, true, "must not declare network"},
		{"multiple calls", func(m map[string]any) { m["usage"].(map[string]any)["call_count"] = int64(2) }, true, "exceeds the local profile"},
		{"output budget", func(m map[string]any) { m["usage"].(map[string]any)["output_bytes"] = int64(1001) }, true, "exceeds the local profile"},
		{"smaller than resource", func(m map[string]any) { m["usage"].(map[string]any)["output_bytes"] = int64(71) }, true, "exceeds the local profile"},
		{"timeout budget", func(m map[string]any) { m["usage"].(map[string]any)["timeout_ms"] = int64(5001) }, true, "exceeds the local profile"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFixture(t)
			tc.edit(f.action)
			if tc.rebind {
				f.rebindAction(t) // Keep the native option valid; reject semantics.
			}
			rejectBuild(t, f.encode(t), tc.why)
		})
	}
}

func TestReceiptMustCloseExactPreGrantScopeAndResource(t *testing.T) {
	testCases := []struct {
		name string
		edit func(*op.ArtifactReceipt)
	}{
		{"receipt path", func(r *op.ArtifactReceipt) { r.Artifact.ArtifactRef = "docs/other.md" }},
		{"receipt content", func(r *op.ArtifactReceipt) { r.Artifact.ArtifactSHA256 = strings.Repeat("b", 64) }},
		{"receipt size", func(r *op.ArtifactReceipt) { r.ContentBytes++ }},
		{"receipt project", func(r *op.ArtifactReceipt) { r.TaskBinding.ProjectID = "other-local-project" }},
		{"receipt policy", func(r *op.ArtifactReceipt) { r.Bindings.PolicySHA256 = strings.Repeat("e", 64) }},
		{"receipt context", func(r *op.ArtifactReceipt) { r.Bindings.ContextSHA256 = strings.Repeat("e", 64) }},
		{"receipt source", func(r *op.ArtifactReceipt) { r.Bindings.SourceTreeSHA256 = strings.Repeat("e", 64) }},
		{"stale declaration", func(r *op.ArtifactReceipt) { r.CreatedAtUnixMS -= maxReceiptAgeMS }},
		{"future declaration", func(r *op.ArtifactReceipt) { r.CreatedAtUnixMS += 101 }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFixture(t)
			tc.edit(&f.receipt)
			f.rebindReceipt(t) // Exact native and plan refs; only close the declared relation.
			rejectBuild(t, f.encode(t), "read declaration")
		})
	}
	t.Run("missing exact reference", func(t *testing.T) {
		f := makeFixture(t)
		ref := &f.plan.Reads[0].Receipt
		ref.ArtifactReceiptSHA256 = strings.Repeat("0", 64)
		ref.ArtifactReceiptID = "artifact-receipt-" + ref.ArtifactReceiptSHA256
		rejectBuild(t, f.encode(t), "detached")
	})
}

func TestRejectsNativeRemoteOrAttemptedAndSelfVerifierDeclarations(t *testing.T) {
	testCases := []struct {
		name string
		edit func(*kd.DecisionTransaction)
		why  string
	}{
		{"nonlocal", func(txn *kd.DecisionTransaction) { txn.TaskBinding.EnvironmentClass = "test" }, "local pre-attempt"},
		{"target", func(txn *kd.DecisionTransaction) {
			value := "unadmitted-target"
			txn.TaskBinding.TargetID = &value
		}, "local pre-attempt"},
		{"declared write", func(txn *kd.DecisionTransaction) {
			txn.WriteSlots = []string{"next"}
		}, "no writes"},
		{"same principal other type", func(txn *kd.DecisionTransaction) {
			txn.Verifier.Principal = txn.Actor
			txn.Verifier.Principal.PrincipalType = "service"
		}, "verifier is outside"},
		{"detached proof kind", func(txn *kd.DecisionTransaction) {
			txn.ProofObligations[0].RequiredEvidenceKinds = []string{"execution_receipt"}
		}, "artifact-receipt proof"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := makeFixture(t)
			tc.edit(&f.transaction)
			rejectBuild(t, f.encode(t), tc.why)
		})
	}
}
