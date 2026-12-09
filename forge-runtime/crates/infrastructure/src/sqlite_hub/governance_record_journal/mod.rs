mod checkpoint;
mod closure;
mod error;
mod projection;
mod read;
mod rows;
pub(super) mod semantic;
mod stored;
mod write;

use crate::runtime_domain::{
    AppendGovernanceRecordBatch, AppendGovernanceRecordBatchResult, GovernanceClaimProvenance,
    GovernanceClaimProvenanceStore, GovernanceRecordInspection, GovernanceRecordJournalStore,
    GovernanceRecordKind, GovernanceRecordListFilter, GovernanceStructuralHead, HubStoreError,
    is_governance_record_identifier,
};

use super::SqliteHubStore;

impl GovernanceClaimProvenanceStore for SqliteHubStore {
    fn inspect_governance_claim_provenance(
        &self,
        claim_record_id: &str,
    ) -> Result<GovernanceClaimProvenance, HubStoreError> {
        if !is_governance_record_identifier(claim_record_id) {
            return Err(error::conflict("claim provenance record ID is invalid"));
        }
        // Do not use the ordinary connector even for a writable store handle.
        // This query may neither create/migrate the DB nor open against live WAL.
        let before = checkpoint::Stamp::capture(&self.database_path)?;
        let mut connection =
            super::schema::open_existing_current_read_only_database(&self.database_path)?;
        let graph = semantic::inspect_claim_provenance(&mut connection, claim_record_id)?;
        if before != checkpoint::Stamp::capture(&self.database_path)? {
            return Err(checkpoint::unavailable("checkpoint changed during read"));
        }
        Ok(graph)
    }
}

impl GovernanceRecordJournalStore for SqliteHubStore {
    fn append_governance_record_batch(
        &self,
        request: &AppendGovernanceRecordBatch,
    ) -> Result<AppendGovernanceRecordBatchResult, HubStoreError> {
        write::append(&mut self.connect()?, request)
    }

    fn inspect_governance_record(
        &self,
        record_id: &str,
        include_record: bool,
    ) -> Result<GovernanceRecordInspection, HubStoreError> {
        read::inspect(&mut self.connect()?, record_id, include_record)
    }

    fn list_governance_records(
        &self,
        filter: &GovernanceRecordListFilter,
    ) -> Result<Vec<GovernanceRecordInspection>, HubStoreError> {
        read::list(&mut self.connect()?, filter)
    }

    fn inspect_governance_structural_head(
        &self,
        record_kind: GovernanceRecordKind,
        aggregate_id: &str,
    ) -> Result<GovernanceStructuralHead, HubStoreError> {
        projection::inspect(&mut self.connect()?, record_kind, aggregate_id)
    }

    fn rebuild_governance_structural_heads(&self) -> Result<usize, HubStoreError> {
        projection::rebuild(&mut self.connect()?)
    }
}

#[cfg(test)]
mod tests;
