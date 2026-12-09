use std::io::{self, Write};

use serde::Serialize;

use crate::runtime_domain::GovernanceClaimProvenance;

#[derive(Debug, Serialize)]
pub struct ProvenanceView {
    api_version: &'static str,
    kind: &'static str,
    interpretation: &'static str,
    provenance: GovernanceClaimProvenance,
}

impl ProvenanceView {
    pub(super) const fn new(provenance: GovernanceClaimProvenance) -> Self {
        Self {
            api_version: "forgeos.governance-claim-provenance/v1",
            kind: "GovernanceClaimProvenance",
            interpretation: "recorded_provenance_only_no_truth_or_authority",
            provenance,
        }
    }

    pub(super) fn write_human(&self, writer: &mut impl Write) -> io::Result<()> {
        writeln!(
            writer,
            "KnowledgeClaim {} ({}): {} claims, {} evidence records",
            self.provenance.claim_record_id,
            self.interpretation,
            self.provenance.claims.len(),
            self.provenance.evidence.len(),
        )?;
        self.write_records(writer)?;
        for edge in &self.provenance.edges {
            writeln!(
                writer,
                "  {} {} {}",
                edge.from_claim_record_id,
                edge.kind.as_str(),
                edge.to_record_id
            )?;
        }
        Ok(())
    }

    fn write_records(&self, writer: &mut impl Write) -> io::Result<()> {
        for claim in &self.provenance.claims {
            writeln!(
                writer,
                "  Claim {} {:?} sequence={} digest={} tree={} batch={}",
                claim.record_id,
                claim.claim_type,
                claim.sequence,
                claim.canonical_sha256,
                claim.source_tree_sha256,
                claim.batch_id
            )?;
        }
        for evidence in &self.provenance.evidence {
            writeln!(
                writer,
                "  Evidence {} {:?} digest={} content={} snapshot={}",
                evidence.record_id,
                evidence.evidence_type,
                evidence.canonical_sha256,
                evidence.source_content_sha256,
                evidence.source_snapshot_sha256
            )?;
        }
        Ok(())
    }
}
