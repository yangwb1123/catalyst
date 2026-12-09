use super::*;

fn chain(depth: usize) -> GovernanceClaimProvenance {
    let id = |index| format!("claim-{index:04}");
    GovernanceClaimProvenance {
        v: GOVERNANCE_RECORD_JOURNAL_VERSION,
        claim_record_id: id(0),
        claims: (0..=depth)
            .map(|index| GovernanceProvenanceClaim {
                record_id: id(index),
                aggregate_id: format!("aggregate-{index:04}"),
                sequence: 1,
                claim_type: ClaimType::Proposal,
                canonical_sha256: "a".repeat(64),
                source_tree_sha256: "b".repeat(64),
                batch_id: format!("governance-record-batch-{}", "c".repeat(64)),
            })
            .collect(),
        evidence: Vec::new(),
        edges: (0..depth)
            .map(|index| GovernanceProvenanceEdge {
                from_claim_record_id: id(index),
                kind: GovernanceProvenanceEdgeKind::DerivedFromClaim,
                to_record_id: id(index + 1),
            })
            .collect(),
    }
}

#[test]
fn provenance_depth_limit_is_inclusive() {
    chain(MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH)
        .validate()
        .expect("inclusive provenance depth");
    let error = chain(MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH + 1)
        .validate()
        .expect_err("too deep");
    assert!(error.message.contains("depth"));
}

#[test]
fn provenance_rejects_cyclic_detached_and_duplicate_inventory() {
    let mut cyclic = chain(2);
    cyclic.edges.push(GovernanceProvenanceEdge {
        from_claim_record_id: "claim-0002".into(),
        kind: GovernanceProvenanceEdgeKind::DerivedFromClaim,
        to_record_id: "claim-0001".into(),
    });
    assert!(cyclic.validate().is_err());

    let mut detached = chain(2);
    detached.edges.remove(1);
    assert!(detached.validate().is_err());

    let mut duplicated = chain(2);
    duplicated.claims[1].aggregate_id = duplicated.claims[0].aggregate_id.clone();
    assert!(duplicated.validate().is_err());
}

#[test]
fn provenance_enforces_observable_native_support_shape() {
    use GovernanceProvenanceEdgeKind::{ContradictingEvidence, SupportingEvidence};

    let mut proof = chain(0);
    proof.evidence.push(GovernanceProvenanceEvidence {
        record_id: "test-evidence".into(),
        evidence_type: EvidenceType::Artifact,
        canonical_sha256: "a".repeat(64),
        source_content_sha256: "b".repeat(64),
        source_snapshot_sha256: "c".repeat(64),
    });
    proof.edges.push(GovernanceProvenanceEdge {
        from_claim_record_id: proof.claim_record_id.clone(),
        kind: ContradictingEvidence,
        to_record_id: "test-evidence".into(),
    });
    for kind in [
        ClaimType::Fact,
        ClaimType::Constraint,
        ClaimType::Lesson,
        ClaimType::Inference,
    ] {
        proof.claims[0].claim_type = kind;
        proof.edges[0].kind = ContradictingEvidence;
        assert!(proof.validate().is_err());
        proof.edges[0].kind = SupportingEvidence;
        proof.validate().expect("native supporting relationship");
    }
}

#[test]
fn provenance_keeps_optional_empty_claims_and_derivation_only_inference() {
    let mut empty = chain(0);
    for kind in [
        ClaimType::Assumption,
        ClaimType::Decision,
        ClaimType::Hypothesis,
        ClaimType::Proposal,
        ClaimType::Unknown,
    ] {
        empty.claims[0].claim_type = kind;
        empty.validate().expect("native support links are optional");
    }
    let mut derived = chain(1);
    derived.claims[0].claim_type = ClaimType::Inference;
    derived
        .validate()
        .expect("inference can have only derivation");
    derived.claims[0].claim_type = ClaimType::Fact;
    assert!(
        derived.validate().is_err(),
        "derivation does not supply Fact support"
    );
}
