use std::sync::Arc;

use crate::runtime_domain::{GovernanceClaimProvenance, GovernanceClaimProvenanceStore};

use super::{
    GovernanceRecordJournalServiceError,
    validation::{inconsistent, validate_identifier},
};

/// Reads recorded claim provenance without granting authority to the records.
pub struct GovernanceClaimProvenanceService {
    store: Arc<dyn GovernanceClaimProvenanceStore>,
}

impl GovernanceClaimProvenanceService {
    #[must_use]
    pub fn new(store: Arc<dyn GovernanceClaimProvenanceStore>) -> Self {
        Self { store }
    }

    /// Checks the exact record selector without opening a journal.
    ///
    /// # Errors
    ///
    /// Returns an input error for a malformed record identifier.
    pub fn preflight(claim_record_id: &str) -> Result<(), GovernanceRecordJournalServiceError> {
        validate_identifier(claim_record_id)
    }

    /// Reads one exact claim's recorded support, contradiction and derivation graph.
    ///
    /// # Errors
    ///
    /// Returns an input, read, integrity, or store-consistency error.
    pub fn inspect(
        &self,
        claim_record_id: &str,
    ) -> Result<GovernanceClaimProvenance, GovernanceRecordJournalServiceError> {
        Self::preflight(claim_record_id)?;
        let provenance = self
            .store
            .inspect_governance_claim_provenance(claim_record_id)?;
        if provenance.claim_record_id != claim_record_id {
            return Err(inconsistent());
        }
        provenance.validate().map_err(|_| inconsistent())?;
        Ok(provenance)
    }
}
