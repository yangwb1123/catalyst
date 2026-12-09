use std::sync::{
    Arc,
    atomic::{AtomicUsize, Ordering},
};

use crate::runtime_domain::{
    GovernanceClaimProvenance, GovernanceClaimProvenanceStore, HubStoreError,
};

use super::{GovernanceClaimProvenanceService, GovernanceRecordJournalServiceError};

struct IncompleteStore {
    claim_record_id: &'static str,
    calls: AtomicUsize,
}

impl GovernanceClaimProvenanceStore for IncompleteStore {
    fn inspect_governance_claim_provenance(
        &self,
        _claim_record_id: &str,
    ) -> Result<GovernanceClaimProvenance, HubStoreError> {
        self.calls.fetch_add(1, Ordering::Relaxed);
        Ok(GovernanceClaimProvenance {
            v: 1,
            claim_record_id: self.claim_record_id.into(),
            claims: vec![],
            evidence: vec![],
            edges: vec![],
        })
    }
}

fn service(response_id: &'static str) -> (GovernanceClaimProvenanceService, Arc<IncompleteStore>) {
    let store = Arc::new(IncompleteStore {
        claim_record_id: response_id,
        calls: AtomicUsize::new(0),
    });
    (GovernanceClaimProvenanceService::new(store.clone()), store)
}

#[test]
fn invalid_selectors_never_call_the_store() {
    let (service, store) = service("claim-record-a");
    for id in ["", "../claim-record-a", "claim with spaces"] {
        assert!(matches!(
            service.inspect(id),
            Err(GovernanceRecordJournalServiceError::InvalidInput { .. })
        ));
    }
    assert_eq!(store.calls.load(Ordering::Relaxed), 0);
}

#[test]
fn missing_graph_and_mismatched_root_are_store_consistency_errors() {
    for returned_id in ["claim-record-a", "claim-record-b"] {
        let (service, store) = service(returned_id);
        assert!(matches!(
            service.inspect("claim-record-a"),
            Err(GovernanceRecordJournalServiceError::InconsistentStoreResult)
        ));
        assert_eq!(store.calls.load(Ordering::Relaxed), 1);
    }
}
