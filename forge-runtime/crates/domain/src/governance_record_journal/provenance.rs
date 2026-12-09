use std::collections::{BTreeMap, BTreeSet};

use serde::Serialize;

use crate::governance_contract::{ClaimType, EvidenceType, GovernanceRecord, KnowledgeClaim};

use super::{
    GOVERNANCE_RECORD_JOURNAL_VERSION, GovernanceRecordJournalError,
    MAX_GOVERNANCE_RECORD_DEPENDENCY_RECORDS, MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH,
    append_validation::validate_evidence_subject,
    invalid, is_governance_record_identifier,
    validation::{lower_sha256, valid_batch_id},
};

/// Maximum number of explicit relationships in one provenance result.
pub const MAX_GOVERNANCE_PROVENANCE_EDGES: usize = 65_536;

/// One bounded, authority-free projection of an exact immutable `KnowledgeClaim`.
///
/// This describes stored declarations, not factual correctness, currentness,
/// evidence authenticity, or authority. Exact records and source bodies are not
/// returned.
#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct GovernanceClaimProvenance {
    pub v: u16,
    pub claim_record_id: String,
    pub claims: Vec<GovernanceProvenanceClaim>,
    pub evidence: Vec<GovernanceProvenanceEvidence>,
    pub edges: Vec<GovernanceProvenanceEdge>,
}

/// Metadata-only identity of an exact stored Claim in the graph.
#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct GovernanceProvenanceClaim {
    pub record_id: String,
    pub aggregate_id: String,
    pub sequence: i64,
    pub claim_type: ClaimType,
    pub canonical_sha256: String,
    pub source_tree_sha256: String,
    pub batch_id: String,
}

/// Metadata-only identity of a native `EvidenceRecord` attached to a Claim.
#[derive(Clone, Debug, Eq, PartialEq, Serialize)]
pub struct GovernanceProvenanceEvidence {
    pub record_id: String,
    pub evidence_type: EvidenceType,
    pub canonical_sha256: String,
    pub source_content_sha256: String,
    pub source_snapshot_sha256: String,
}

/// Only these native relationships can constitute Claim provenance.
#[derive(Clone, Copy, Debug, Eq, Ord, PartialEq, PartialOrd, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum GovernanceProvenanceEdgeKind {
    ContradictingEvidence,
    DerivedFromClaim,
    SupportingEvidence,
}

impl GovernanceProvenanceEdgeKind {
    /// Returns the stable wire label used by the metadata-only read.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::ContradictingEvidence => "contradicting_evidence",
            Self::DerivedFromClaim => "derived_from_claim",
            Self::SupportingEvidence => "supporting_evidence",
        }
    }
}

/// An exact relationship from the source Claim to its declared target record.
#[derive(Clone, Debug, Eq, Ord, PartialEq, PartialOrd, Serialize)]
pub struct GovernanceProvenanceEdge {
    pub from_claim_record_id: String,
    pub kind: GovernanceProvenanceEdgeKind,
    pub to_record_id: String,
}

impl GovernanceClaimProvenance {
    /// Checks that this is one closed, ordered and bounded provenance graph.
    ///
    /// # Errors
    ///
    /// Returns an error for malformed metadata, missing or extra vertices,
    /// ambiguous evidence polarity, cycles, or excessive graph size/depth.
    pub fn validate(&self) -> Result<(), GovernanceRecordJournalError> {
        if self.v != GOVERNANCE_RECORD_JOURNAL_VERSION
            || !is_governance_record_identifier(&self.claim_record_id)
            || self.claims.len().saturating_add(self.evidence.len())
                > MAX_GOVERNANCE_RECORD_DEPENDENCY_RECORDS
            || self.edges.len() > MAX_GOVERNANCE_PROVENANCE_EDGES
        {
            return Err(invalid(
                "claim provenance envelope exceeds its exact bounds",
            ));
        }
        let claims = self.claim_index()?;
        let evidence = self.evidence_ids(&claims)?;
        let root = *claims
            .get(self.claim_record_id.as_str())
            .ok_or_else(|| invalid("claim provenance root is missing"))?;
        let graph = self.index_edges(&claims, &evidence)?;
        graph.validate(root)
    }

    fn claim_index(&self) -> Result<BTreeMap<&str, usize>, GovernanceRecordJournalError> {
        let ids = self.claims.iter().map(|claim| claim.record_id.as_str());
        let mut versions = BTreeSet::new();
        if !strict_ids(ids.clone())
            || self.claims.iter().any(|claim| {
                !claim.valid_metadata()
                    || !versions.insert((claim.aggregate_id.as_str(), claim.sequence))
            })
        {
            return Err(invalid("claim provenance claim inventory is invalid"));
        }
        Ok(ids.enumerate().map(|(index, id)| (id, index)).collect())
    }

    fn evidence_ids(
        &self,
        claims: &BTreeMap<&str, usize>,
    ) -> Result<BTreeSet<&str>, GovernanceRecordJournalError> {
        let ids = self.evidence.iter().map(|item| item.record_id.as_str());
        if !strict_ids(ids.clone())
            || ids.clone().any(|id| claims.contains_key(id))
            || self.evidence.iter().any(|item| !item.valid_metadata())
        {
            return Err(invalid("claim provenance evidence inventory is invalid"));
        }
        Ok(ids.collect())
    }

    fn index_edges(
        &self,
        claims: &BTreeMap<&str, usize>,
        evidence: &BTreeSet<&str>,
    ) -> Result<Derivations, GovernanceRecordJournalError> {
        if !self.edges.windows(2).all(|pair| pair[0] < pair[1]) {
            return Err(invalid("claim provenance edges are not strictly ordered"));
        }
        let mut graph = Derivations::new(claims.len());
        let mut evidence_links = BTreeSet::new();
        let mut used_evidence = BTreeSet::new();
        let mut supporting = vec![false; claims.len()];
        for edge in &self.edges {
            let from = *claims
                .get(edge.from_claim_record_id.as_str())
                .ok_or_else(|| invalid("claim provenance edge source is missing"))?;
            let target = edge.to_record_id.as_str();
            if edge.kind == GovernanceProvenanceEdgeKind::DerivedFromClaim {
                let to = *claims
                    .get(target)
                    .ok_or_else(|| invalid("provenance derivation must target a Claim"))?;
                graph.link(from, to);
            } else {
                if !evidence.contains(target) || !evidence_links.insert((from, target)) {
                    return Err(invalid("invalid or ambiguous provenance evidence link"));
                }
                used_evidence.insert(target);
                supporting[from] |= edge.kind == GovernanceProvenanceEdgeKind::SupportingEvidence;
            }
        }
        if used_evidence != *evidence {
            return Err(invalid(
                "claim provenance contains unattached EvidenceRecords",
            ));
        }
        self.validate_claim_support(&supporting, &graph)?;
        Ok(graph)
    }

    fn validate_claim_support(
        &self,
        supporting: &[bool],
        graph: &Derivations,
    ) -> Result<(), GovernanceRecordJournalError> {
        // Mirror the observable part of the strict native Claim support shape:
        // contradictory evidence cannot supply support.
        for (index, claim) in self.claims.iter().enumerate() {
            let valid = match claim.claim_type {
                ClaimType::Fact | ClaimType::Constraint | ClaimType::Lesson => supporting[index],
                ClaimType::Inference => supporting[index] || !graph.children[index].is_empty(),
                _ => true,
            };
            if !valid {
                return Err(invalid(
                    "claim provenance lacks native supporting relationships",
                ));
            }
        }
        Ok(())
    }
}

impl GovernanceProvenanceClaim {
    fn valid_metadata(&self) -> bool {
        is_governance_record_identifier(&self.aggregate_id)
            && self.sequence > 0
            && lower_sha256(&self.canonical_sha256)
            && lower_sha256(&self.source_tree_sha256)
            && valid_batch_id(&self.batch_id)
    }
}

impl GovernanceProvenanceEvidence {
    fn valid_metadata(&self) -> bool {
        lower_sha256(&self.canonical_sha256)
            && lower_sha256(&self.source_content_sha256)
            && lower_sha256(&self.source_snapshot_sha256)
    }
}

fn strict_ids<'a>(ids: impl Iterator<Item = &'a str>) -> bool {
    let mut previous = "";
    for id in ids {
        if !is_governance_record_identifier(id) || previous >= id {
            return false;
        }
        previous = id;
    }
    true
}

struct Derivations {
    children: Vec<Vec<usize>>,
    incoming: Vec<usize>,
}

impl Derivations {
    fn new(claims: usize) -> Self {
        Self {
            children: vec![Vec::new(); claims],
            incoming: vec![0; claims],
        }
    }

    fn link(&mut self, from: usize, to: usize) {
        self.children[from].push(to);
        self.incoming[to] += 1;
    }

    fn validate(mut self, root: usize) -> Result<(), GovernanceRecordJournalError> {
        if self.incoming[root] != 0 {
            return Err(invalid("claim provenance root has an incoming derivation"));
        }
        let mut pending = vec![root];
        let mut max_depth = vec![0; self.children.len()];
        let mut reached = 0;
        // Starting only at the root also rejects disconnected roots/components.
        while let Some(node) = pending.pop() {
            reached += 1;
            for child in self.children[node].iter().copied() {
                max_depth[child] = max_depth[child].max(max_depth[node] + 1);
                if max_depth[child] > MAX_GOVERNANCE_RECORD_REFERENCE_DEPTH {
                    return Err(invalid(
                        "claim provenance derivation exceeds its depth bound",
                    ));
                }
                self.incoming[child] -= 1;
                if self.incoming[child] == 0 {
                    pending.push(child);
                }
            }
        }
        if reached != self.children.len() {
            return Err(invalid("claim provenance has cyclic or unreachable Claims"));
        }
        Ok(())
    }
}

/// Verifies an exact declared edge between two strictly decoded journal records.
///
/// # Errors
///
/// Returns an error if the edge is absent, wrongly typed, or lacks the native
/// evidence-subject relation. Reads can separately restrict visibility.
pub fn validate_governance_claim_provenance_relation(
    claim: &KnowledgeClaim,
    kind: GovernanceProvenanceEdgeKind,
    target: &GovernanceRecord,
) -> Result<(), GovernanceRecordJournalError> {
    let metadata = target.metadata();
    let refs = match kind {
        GovernanceProvenanceEdgeKind::ContradictingEvidence => {
            &claim.spec.contradicting_evidence_record_ids
        }
        GovernanceProvenanceEdgeKind::DerivedFromClaim => &claim.spec.derived_from_claim_record_ids,
        GovernanceProvenanceEdgeKind::SupportingEvidence => {
            &claim.spec.supporting_evidence_record_ids
        }
    };
    if refs.binary_search(&metadata.record_id).is_err() {
        return Err(invalid("claim provenance relationship is not declared"));
    }
    match (kind, target) {
        (GovernanceProvenanceEdgeKind::DerivedFromClaim, GovernanceRecord::Claim(_)) => Ok(()),
        (
            GovernanceProvenanceEdgeKind::ContradictingEvidence
            | GovernanceProvenanceEdgeKind::SupportingEvidence,
            GovernanceRecord::Evidence(evidence),
        ) => validate_evidence_subject(&claim.spec.subject, evidence),
        _ => Err(invalid("claim provenance target kind is invalid")),
    }
}

#[cfg(test)]
mod tests;
