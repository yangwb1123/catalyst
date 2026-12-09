package deletionimpact

import (
	"fmt"
	"slices"
	"strings"

	"forgeos/forge-core/internal/cognitiveatomcontract"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/governancecontract"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourceevidence"
)

type knowledgeAssumption struct {
	AtomSHA256         string                            `json:"atom_sha256"`
	AuthorityRef       *string                           `json:"authority_ref"`
	ClaimRecordID      string                            `json:"claim_record_id"`
	ClaimSHA256        string                            `json:"claim_sha256"`
	ClaimType          string                            `json:"claim_type"`
	Currentness        string                            `json:"currentness"`
	EvidenceStatus     string                            `json:"evidence_status"`
	HardGateEligible   bool                              `json:"hard_gate_eligible"`
	Hardness           string                            `json:"hardness"`
	InstructionAllowed bool                              `json:"instruction_allowed"`
	Owner              governancecontract.ClaimOwner     `json:"owner"`
	Proposition        cognitiveatomcontract.Proposition `json:"proposition"`
	State              string                            `json:"state"`
	ValidationPlan     governancecontract.ValidationPlan `json:"validation_plan"`
	ValidUntilUnixMS   int64                             `json:"valid_until_unix_ms"`
}

func projectKnowledgeAssumption(req KnowledgeRequest, anchor sourceevidence.Anchor) (knowledgeAssumption, error) {
	record, err := governancecontract.DecodeRecord(req.AssumptionJSON)
	if err != nil {
		return knowledgeAssumption{}, fmt.Errorf("employee knowledge assumption: %w", err)
	}
	claim := record.Claim
	if err := validateKnowledgeAssumption(claim); err != nil {
		return knowledgeAssumption{}, err
	}
	if err := bindKnowledgeAssumption(claim.Metadata, req.Source, anchor); err != nil {
		return knowledgeAssumption{}, err
	}
	atom, err := projectKnowledgeAtom(req.TaskID, record)
	if err != nil {
		return knowledgeAssumption{}, err
	}
	return knowledgeAssumption{
		AtomSHA256: atom.Digest(), AuthorityRef: atom.Spec.AuthorityRef, ClaimRecordID: claim.Metadata.RecordID,
		ClaimSHA256: claim.Integrity.CanonicalSHA256, ClaimType: atom.Spec.AtomType, Currentness: "not_evaluated",
		EvidenceStatus: "no_supporting_evidence_supplied", Hardness: atom.Spec.Hardness,
		InstructionAllowed: atom.Spec.InstructionAllowed, Owner: claim.Spec.Owner, Proposition: atom.Spec.Proposition,
		State: atom.Spec.EpistemicState, ValidationPlan: *claim.Spec.ValidationPlan, ValidUntilUnixMS: *claim.Status.ValidUntilUnixMS,
	}, nil
}

func validateKnowledgeAssumption(claim *governancecontract.KnowledgeClaim) error {
	if claim == nil || claim.Spec.ClaimType != "assumption" || claim.Status.State != "open" {
		return fmt.Errorf("employee knowledge requires an open assumption")
	}
	spec := claim.Spec
	if spec.Subject != "employee-directory" || spec.Predicate != "ldap_sync" ||
		spec.ObjectType != "boolean" || spec.ObjectValue != (governancecontract.Scalar{Kind: "boolean", Boolean: true}) {
		return fmt.Errorf("employee knowledge assumption must select the unobserved LDAP synchronization proposition")
	}
	if len(spec.SupportingEvidenceRecordIDs)+len(spec.ContradictingEvidenceRecordIDs)+len(spec.DerivedFromClaimRecordIDs) != 0 ||
		spec.DecisionAuthority != nil || claim.Metadata.Sequence != 1 || len(claim.Metadata.SupersedesRecordIDs) != 0 {
		return fmt.Errorf("employee knowledge accepts only one unsupported, independent assumption with no authority")
	}
	plan := spec.ValidationPlan
	if plan == nil || plan.OwnerID != spec.Owner.PrincipalID || strings.TrimSpace(plan.Method) == "" ||
		strings.TrimSpace(plan.ImpactIfFalse) == "" || claim.Status.ValidUntilUnixMS == nil ||
		plan.DueAtUnixMS >= *claim.Status.ValidUntilUnixMS || claim.Status.ValidFromUnixMS >= plan.DueAtUnixMS ||
		!slices.Contains(plan.RequiredEvidenceTypes, "repo_locator") || !slices.Contains(plan.RequiredEvidenceTypes, "test_run") {
		return fmt.Errorf("employee knowledge requires a named owner, verification plan, error impact and a deadline before expiry")
	}
	return nil
}

func bindKnowledgeAssumption(meta governancecontract.Metadata, req Request, anchor sourceevidence.Anchor) error {
	production, err := gopackagedependencyobservationproducer.DecodeProduction(req.Index.GoProduction)
	if err != nil {
		return fmt.Errorf("employee knowledge source binding: %w", err)
	}
	project, err := projectsnapshot.Decode(req.Index.ProjectProduction)
	if err != nil {
		return fmt.Errorf("employee knowledge project binding: %w", err)
	}
	// SourceTreeSHA256 names the selected Go producer's digest, not a hash of
	// all source. The exact project capture is a separate declared context
	// binding. Neither comparison authenticates the author or Git observer.
	source := production.Package().GraphObservation.Source
	revision := project.Envelope().Snapshot.SourceManifest.SourceRevision
	if meta.ContextSHA256 != anchor.EnvelopeSHA256 || meta.CreatedBy.RunID != anchor.RunID ||
		meta.ProjectID != anchor.ProjectID || meta.SourceRevision != source.SourceRevision || meta.SourceRevision != revision ||
		meta.SourceTreeSHA256 != source.SourceTreeSHA256 {
		return fmt.Errorf("employee knowledge assumption does not bind the exact selected source capture")
	}
	return nil
}

func projectKnowledgeAtom(taskID string, record *governancecontract.Record) (*cognitiveatomcontract.CognitiveAtom, error) {
	claim := record.RecordJSON()
	set := make([]byte, 0, len(claim)+2)
	set = append(set, '[')
	set = append(set, claim...)
	set = append(set, ']')
	projection, err := cognitiveatomcontract.ProjectRecordSet(taskID, set)
	if err != nil {
		return nil, fmt.Errorf("employee knowledge assumption shadow projection: %w", err)
	}
	if len(projection.Atoms) != 1 {
		return nil, fmt.Errorf("employee knowledge requires one shadow atom")
	}
	atom := projection.Atoms[0]
	if atom.Spec.AtomType != "assumption" || atom.Spec.EpistemicState != "open" ||
		atom.Spec.Hardness != "none" || atom.Spec.InstructionAllowed || atom.Spec.AuthorityRef != nil || atom.Digest() == "" {
		return nil, fmt.Errorf("employee knowledge assumption shadow scope differs")
	}
	return atom, nil
}
