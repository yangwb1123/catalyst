package deletionimpact

import (
	"bytes"
	"strings"
	"testing"

	"forgeos/forge-core/internal/governancecontract"
	"forgeos/forge-core/internal/sourceevidence"
)

func TestSourceBoundEmployeeKnowledgeRejectsAssumptionPromotion(t *testing.T) {
	base := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	for _, test := range []struct {
		name, want string
		change     func(*governancecontract.KnowledgeClaim)
	}{
		{"fact with invented support", "requires an open assumption", func(c *governancecontract.KnowledgeClaim) {
			*c = employeeLDAPFactCandidate(*c)
			c.Spec.SupportingEvidenceRecordIDs = []string{"invented-test"}
		}},
		{"validated", "requires unavailable authority", func(c *governancecontract.KnowledgeClaim) { c.Status.State = "validated" }},
		{"testing", "requires an open assumption", func(c *governancecontract.KnowledgeClaim) { c.Status.State = "testing" }},
		{"wrong proposition", "synchronization proposition", func(c *governancecontract.KnowledgeClaim) { c.Spec.ObjectValue.Boolean = false }},
		{"claimed authority", "decision_authority is unavailable", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.DecisionAuthority = &governancecontract.DecisionAuthority{ApprovalRef: "invented-approval"}
		}},
		{"support id", "unsupported, independent assumption", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.SupportingEvidenceRecordIDs = []string{"unreviewed-support"}
		}},
		{"derived id", "unsupported, independent assumption", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.DerivedFromClaimRecordIDs = []string{"unknown-ancestor"}
		}},
		{"contradiction id", "unsupported, independent assumption", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.ContradictingEvidenceRecordIDs = []string{"invented-contradiction"}
		}},
		{"unowned history", "unsupported, independent assumption", func(c *governancecontract.KnowledgeClaim) { c.Metadata.Sequence = 2 }},
		{"missing plan", "validation_plan presence", func(c *governancecontract.KnowledgeClaim) { c.Spec.ValidationPlan = nil }},
		{"owner substitution", "named owner", func(c *governancecontract.KnowledgeClaim) { c.Spec.ValidationPlan.OwnerID = "different-owner" }},
		{"missing verification text", "verification plan", func(c *governancecontract.KnowledgeClaim) { c.Spec.ValidationPlan.Method = "  " }},
		{"insufficient verification evidence types", "verification plan", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.ValidationPlan.RequiredEvidenceTypes = []string{"repo_locator"}
		}},
		{"blank impact", "error impact", func(c *governancecontract.KnowledgeClaim) { c.Spec.ValidationPlan.ImpactIfFalse = "  " }},
		{"missing expiry", "deadline before expiry", func(c *governancecontract.KnowledgeClaim) { c.Status.ValidUntilUnixMS = nil }},
		{"deadline at expiry", "deadline before expiry", func(c *governancecontract.KnowledgeClaim) {
			c.Spec.ValidationPlan.DueAtUnixMS = *c.Status.ValidUntilUnixMS
		}},
		{"missed before valid from", "deadline before expiry", func(c *governancecontract.KnowledgeClaim) {
			c.Status.ValidFromUnixMS = c.Spec.ValidationPlan.DueAtUnixMS
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertRejectedKnowledgeClaim(t, base, test.want, test.change)
		})
	}
}

func TestSourceBoundEmployeeKnowledgeRejectsCrossBoundAssumptions(t *testing.T) {
	base := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	for _, test := range []struct {
		name   string
		change func(*governancecontract.Metadata)
	}{
		{"context", func(m *governancecontract.Metadata) { m.ContextSHA256 = rawDigest([]byte("other capture")) }},
		{"project", func(m *governancecontract.Metadata) { m.ProjectID = "other-project" }},
		{"run", func(m *governancecontract.Metadata) { m.CreatedBy.RunID = "other-run" }},
		{"revision", func(m *governancecontract.Metadata) { m.SourceRevision = "git-sha1:" + strings.Repeat("a", 40) }},
		{"selected Go source", func(m *governancecontract.Metadata) { m.SourceTreeSHA256 = rawDigest([]byte("other Go selection")) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertRejectedKnowledgeClaim(t, base, "does not bind the exact selected source capture", func(c *governancecontract.KnowledgeClaim) {
				test.change(&c.Metadata)
			})
		})
	}
}

func assertRejectedKnowledgeClaim(t *testing.T, base KnowledgeRequest, want string, change func(*governancecontract.KnowledgeClaim)) {
	t.Helper()
	claim := decodeSourceKnowledgeFixture(t, base.AssumptionJSON).Claim
	change(claim)
	base.AssumptionJSON = sealEmployeeClaimFixture(t, *claim)
	assertRejectedKnowledge(t, base, want)
}

func assertRejectedKnowledge(t *testing.T, req KnowledgeRequest, want string) {
	t.Helper()
	if result, err := BuildKnowledgeAssessment(req); result != nil || err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("wanted employee knowledge failure %q, got %v", want, err)
	}
}

func TestSourceBoundEmployeeKnowledgeRejectsRecaptureAndGoRevisionSplice(t *testing.T) {
	fixture, _, initial := newLinkedEmployeeFixture(t)
	old := newKnowledgeFixture(t, initial)
	original, oldReport := requireKnowledge(t, old)
	fixture.write(t, "unrelated-evidence-scope.txt", []byte("synthetic change outside Go and SQLite selection\n"))
	drift := captureLinkedEmployee(t, fixture, initial)
	changed := newKnowledgeFixture(t, drift)
	next, newReport := requireKnowledge(t, changed)
	if bytes.Equal(original, next) || oldReport.Capture.ManifestSHA256 == newReport.Capture.ManifestSHA256 ||
		*oldReport.SelectedTable != *newReport.SelectedTable {
		t.Fatal("test must change the actual capture while retaining the selected declaration witness")
	}
	stale := old
	stale.Source = drift
	assertRejectedKnowledge(t, stale, "does not bind the exact selected source capture")
	if err := ReplayKnowledgeAssessment(original, changed); err == nil || !strings.Contains(err.Error(), "not the exact input reconstruction") {
		t.Fatalf("old report replay unexpectedly accepts freshly bound assessment: %v", err)
	}
	fixture.commit(t)
	newHead := captureLinkedEmployee(t, fixture, initial)
	anchor, err := sourceevidence.Decode(newHead.Index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	spliced := old
	spliced.Source.Index.ProjectProduction = newHead.Index.ProjectProduction
	assertRejectedKnowledgeClaim(t, spliced, "does not bind the exact selected source capture", func(c *governancecontract.KnowledgeClaim) {
		c.Metadata.ContextSHA256 = anchor.Anchor().EnvelopeSHA256
	})
}

func TestSourceBoundEmployeeKnowledgeRejectsNoncanonicalAndStaleInputs(t *testing.T) {
	base := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	for _, test := range []struct {
		name, want string
		change     func(*KnowledgeRequest)
	}{
		{"empty claim", "outside byte bounds", func(r *KnowledgeRequest) { r.AssumptionJSON = nil }},
		{"oversize claim", "outside byte bounds", func(r *KnowledgeRequest) { r.AssumptionJSON = make([]byte, maxAssumptionBytes+1) }},
		{"padded claim", "canonical", func(r *KnowledgeRequest) { r.AssumptionJSON = append(bytes.Clone(r.AssumptionJSON), '\n') }},
		{"invalid proposed literal", "one bounded literal identifier", func(r *KnowledgeRequest) { name := "users WHERE 1=1"; r.ProposedTable = &name }},
		{"invalid task identity", "task_id", func(r *KnowledgeRequest) { r.TaskID = "contains spaces" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := base
			test.change(&req)
			assertRejectedKnowledge(t, req, test.want)
		})
	}
	modified := bytes.ReplaceAll(base.Source.Index.SQLiteSource, []byte("employee_account"), []byte("archive_accounts"))
	if len(modified) != len(base.Source.Index.SQLiteSource) || bytes.Equal(modified, base.Source.Index.SQLiteSource) {
		t.Fatal("counterexample must change the SQL bytes without changing path or length")
	}
	base.Source.Index.SQLiteSource = modified
	assertRejectedKnowledge(t, base, "preimage is not the exact regular spine entry (sqlite-migration-declarations/v1)")
}

func TestSourceBoundEmployeeKnowledgeRejectsResealedReplayPromotion(t *testing.T) {
	req := newKnowledgeFixture(t, employeeAssessmentRequest(t))
	original, _ := requireKnowledge(t, req)
	for _, test := range []struct {
		name   string
		change func(*knowledgeAssessment)
	}{
		{"invented table", func(v *knowledgeAssessment) {
			v.SelectedTable.Name = "users"
			v.TableComparison.Status = "matches_selected_declaration_spelling"
		}},
		{"wrong byte span", func(v *knowledgeAssessment) { v.SelectedTable.NameRange.StartByte++ }},
		{"permission promotion", func(v *knowledgeAssessment) { v.Assumption.InstructionAllowed = true }},
		{"gate promotion", func(v *knowledgeAssessment) { v.Assumption.HardGateEligible = true; v.Assumption.Hardness = "required" }},
		{"fact promotion", func(v *knowledgeAssessment) { v.Assumption.ClaimType = "fact"; v.Assumption.State = "confirmed" }},
		{"absence claim", func(v *knowledgeAssessment) { v.Assumption.EvidenceStatus = "absent_from_repository" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, result := requireKnowledge(t, req)
			test.change(&result)
			forged, err := sealKnowledge(result)
			if err != nil || bytes.Equal(original, forged) {
				t.Fatalf("counterexample must produce distinct sealed bytes: %v", err)
			}
			if err := ReplayKnowledgeAssessment(forged, req); err == nil || !strings.Contains(err.Error(), "not the exact input reconstruction") {
				t.Fatalf("replay accepted resealed promotion: %v", err)
			}
		})
	}
}
