use std::collections::{BTreeMap, VecDeque, btree_map::Entry};

use rusqlite::{Connection, TransactionBehavior};

use crate::runtime_domain::governance_contract::{GovernanceRecord, KnowledgeClaim};
use crate::runtime_domain::{
    GOVERNANCE_RECORD_JOURNAL_VERSION, GovernanceClaimProvenance, GovernanceProvenanceClaim,
    GovernanceProvenanceEdge, GovernanceProvenanceEdgeKind, GovernanceProvenanceEvidence,
    HubStoreError, MAX_GOVERNANCE_PROVENANCE_EDGES, MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH,
    validate_governance_claim_provenance_relation,
};

use super::super::{error, rows};
use super::batch_validation::{BatchVerifier, CachedRecord};

pub(in crate::sqlite_hub::governance_record_journal) fn inspect(
    connection: &mut Connection,
    claim_record_id: &str,
) -> Result<GovernanceClaimProvenance, HubStoreError> {
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(error::read)?;
    if rows::find_record(&transaction, claim_record_id, false)?.is_none() {
        return Err(error::not_found(claim_record_id));
    }
    let mut batches = BatchVerifier::provenance(&transaction);
    let root = batches.load_provenance(claim_record_id)?;
    if !matches!(root.record, GovernanceRecord::Claim(_)) {
        return Err(error::conflict(
            "claim provenance requires a KnowledgeClaim record ID",
        ));
    }
    let mut inventory = Inventory::default();
    inventory.include(root, 0);
    while let Some((claim, depth)) = inventory.pending.pop_front() {
        expand(&mut batches, &mut inventory, &claim, depth)?;
    }
    let graph = inventory.finish(claim_record_id)?;
    transaction.commit().map_err(error::read)?;
    Ok(graph)
}

fn expand(
    batches: &mut BatchVerifier<'_>,
    inventory: &mut Inventory,
    claim: &KnowledgeClaim,
    depth: usize,
) -> Result<(), HubStoreError> {
    use GovernanceProvenanceEdgeKind::{
        ContradictingEvidence, DerivedFromClaim, SupportingEvidence,
    };
    // Supersession is chronological metadata, not provenance evidence.
    for (kind, targets) in [
        (
            ContradictingEvidence,
            &claim.spec.contradicting_evidence_record_ids,
        ),
        (DerivedFromClaim, &claim.spec.derived_from_claim_record_ids),
        (
            SupportingEvidence,
            &claim.spec.supporting_evidence_record_ids,
        ),
    ] {
        if kind == DerivedFromClaim
            && !targets.is_empty()
            && depth >= MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH
        {
            return Err(error::corrupt(
                "claim provenance derivation exceeds its depth bound",
            ));
        }
        for id in targets {
            if inventory.edges.len() >= MAX_GOVERNANCE_PROVENANCE_EDGES {
                return Err(HubStoreError::Unavailable {
                    message: "claim provenance exceeds its edge limit".into(),
                });
            }
            batches.spend(1)?;
            let target = batches.load_provenance(id)?;
            validate_governance_claim_provenance_relation(claim, kind, &target.record)
                .map_err(|problem| error::corrupt(problem.message))?;
            require_profile(claim, &target.record)?;
            inventory.include(target, depth + 1);
            inventory.edges.push(GovernanceProvenanceEdge {
                from_claim_record_id: claim.metadata.record_id.clone(),
                kind,
                to_record_id: id.clone(),
            });
        }
    }
    Ok(())
}

fn require_profile(claim: &KnowledgeClaim, target: &GovernanceRecord) -> Result<(), HubStoreError> {
    let metadata = target.metadata();
    let later_evidence = match target {
        GovernanceRecord::Evidence(evidence) => {
            evidence.spec.observed_at_unix_ms > claim.metadata.created_at_unix_ms
        }
        GovernanceRecord::Claim(_) => false,
    };
    if claim.metadata.project_id != metadata.project_id
        || claim.metadata.scope != metadata.scope
        || metadata.created_at_unix_ms > claim.metadata.created_at_unix_ms
        || later_evidence
    {
        // A legal declaration may be outside this narrower read. Do not
        // disclose another project or describe valid storage as corrupt.
        return Err(error::conflict(
            "claim provenance target is outside the exact project, scope or time profile",
        ));
    }
    Ok(())
}

#[derive(Default)]
struct Inventory {
    claims: BTreeMap<String, GovernanceProvenanceClaim>,
    evidence: BTreeMap<String, GovernanceProvenanceEvidence>,
    edges: Vec<GovernanceProvenanceEdge>,
    pending: VecDeque<(KnowledgeClaim, usize)>,
}

impl Inventory {
    fn include(&mut self, verified: &CachedRecord, depth: usize) {
        let metadata = &verified.metadata;
        let id = &metadata.record_id;
        match &verified.record {
            GovernanceRecord::Claim(claim) => {
                if let Entry::Vacant(entry) = self.claims.entry(id.clone()) {
                    entry.insert(GovernanceProvenanceClaim {
                        record_id: id.clone(),
                        aggregate_id: metadata.aggregate_id.clone(),
                        sequence: metadata.sequence,
                        claim_type: claim.spec.claim_type,
                        canonical_sha256: metadata.canonical_sha256.clone(),
                        source_tree_sha256: claim.metadata.source_tree_sha256.clone(),
                        batch_id: metadata.batch_id.clone(),
                    });
                    self.pending.push_back((claim.clone(), depth));
                }
            }
            GovernanceRecord::Evidence(evidence) => {
                self.evidence
                    .entry(id.clone())
                    .or_insert_with(|| GovernanceProvenanceEvidence {
                        record_id: id.clone(),
                        evidence_type: evidence.spec.evidence_type,
                        canonical_sha256: metadata.canonical_sha256.clone(),
                        source_content_sha256: evidence.spec.locator.content_sha256.clone(),
                        source_snapshot_sha256: evidence
                            .spec
                            .source_snapshot
                            .snapshot_sha256
                            .clone(),
                    });
            }
        }
    }

    fn finish(mut self, claim_record_id: &str) -> Result<GovernanceClaimProvenance, HubStoreError> {
        self.edges.sort_unstable();
        let graph = GovernanceClaimProvenance {
            v: GOVERNANCE_RECORD_JOURNAL_VERSION,
            claim_record_id: claim_record_id.into(),
            claims: self.claims.into_values().collect(),
            evidence: self.evidence.into_values().collect(),
            edges: self.edges,
        };
        graph
            .validate()
            .map_err(|problem| error::corrupt(problem.message))?;
        Ok(graph)
    }
}
